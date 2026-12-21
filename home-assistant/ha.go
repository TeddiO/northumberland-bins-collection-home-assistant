package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

type homeAssistant struct {
	client         *http.Client
	baseURL, token string
}

type appInfo struct {
	Options     AppOptions `json:"options"`
	IngressPort int        `json:"ingress_port"`
}

func (ha *homeAssistant) request(path string, body io.Reader) (*http.Response, error) {
	method := http.MethodGet
	if body != nil {
		method = http.MethodPost
	}

	req, err := http.NewRequest(method, ha.baseURL+path, body)
	if err != nil {
		return nil, err
	}

	req.Header.Set("Authorization", "Bearer "+ha.token)
	req.Header.Set("Content-Type", "application/json")

	return ha.client.Do(req)
}

func (ha *homeAssistant) info() (appInfo, error) {
	resp, err := ha.request("/addons/self/info", nil)
	if err != nil {
		return appInfo{}, fmt.Errorf("read Supervisor options: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return appInfo{}, fmt.Errorf("read Supervisor options: HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Result string  `json:"result"`
		Data   appInfo `json:"data"`
	}

	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		return appInfo{}, fmt.Errorf("decode Supervisor options: %w", err)
	}

	if payload.Result != "ok" || payload.Data.IngressPort <= 0 || payload.Data.IngressPort > 65535 {
		return appInfo{}, errors.New("Supervisor did not provide a valid ingress port")
	}

	return payload.Data, nil
}

type sensorState struct {
	State      string         `json:"state"`
	Attributes map[string]any `json:"attributes"`
}

const source = "northumberland_bins"

func (ha *homeAssistant) syncSensors(result Result) error {
	var failures []error

	for _, sensor := range []struct{ id, name, kind string }{
		{"next_bin_collection", "Next Bin Collection", ""},
		{"next_general_waste_collection", "Next General Waste Collection", "general"},
		{"next_recycling_collection", "Next Recycling Collection", "recycling"},
		{"next_garden_waste_collection", "Next Garden Waste Collection", "garden"},
	} {
		state := sensorState{"unknown", map[string]any{
			"friendly_name": sensor.name, "device_class": "date", "source": source,
			"fetched_at": result.FetchedAt.Format(time.RFC3339Nano),
		}}

		if result.Status == statusError || result.Status == statusValidationRequired {
			state.State = "unavailable"
		}

		for _, c := range result.Collections {
			if sensor.kind == "" || c.Type == sensor.kind {
				state.State = c.Date
				break
			}
		}

		if sensor.kind == "" {
			state.Attributes["collections"] = result.Collections
			state.Attributes["status"] = result.Status
			state.Attributes["available"] = result.Available
			state.Attributes["address"] = result.Address

			if result.Status == statusError {
				// Raw upstream errors can include response bodies and URLs.
				state.Attributes["warning"] = "Could not retrieve collection dates from the council."
			} else if result.Warning != "" {
				state.Attributes["warning"] = result.Warning
			}
		}

		id := "sensor.northumberland_" + sensor.id
		if err := ha.ensureState(id, state); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", id, err))
		}
	}

	return errors.Join(failures...)
}

// Core drops REST-created states on restart. Restore missing states from
// memory without polling the council or overwriting another integration.
func (ha *homeAssistant) ensureState(id string, want sensorState) error {
	path := "/core/api/states/" + id
	resp, err := ha.request(path, nil)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		var current sensorState
		if err := json.NewDecoder(resp.Body).Decode(&current); err != nil {
			return err
		}

		if current.Attributes["source"] != source {
			return errors.New("entity ID already in use")
		}

		if current.Attributes["fetched_at"] == want.Attributes["fetched_at"] && current.State == want.State {
			return nil
		}
	case http.StatusNotFound:
	default:
		return fmt.Errorf("read state: HTTP %d", resp.StatusCode)
	}

	data, err := json.Marshal(want)
	if err != nil {
		return err
	}

	updated, err := ha.request(path, bytes.NewReader(data))
	if err != nil {
		return err
	}
	defer updated.Body.Close()

	if updated.StatusCode != http.StatusOK && updated.StatusCode != http.StatusCreated {
		return fmt.Errorf("publish state: HTTP %d", updated.StatusCode)
	}

	return nil
}
