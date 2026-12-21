# Northumberland Bins for Home Assistant

Displays upcoming bin collection dates from Northumberland County Council in Home Assistant.

> **Upgrading from 1.0.x to 1.1?** The sensor IDs have changed. [Follow the migration steps](#upgrading-from-10x) to remove the old REST configuration and update your dashboards and automations.

## Requirements

- Home Assistant OS or another installation with app support
- A valid property UPRN

## Find your UPRN

Use [uprn.uk/map](https://uprn.uk/map) or a similar service to find the UPRN for the property.

The council uses a 12-digit address identifier. If your UPRN has 11 digits, add a leading `0`. For example, `10001018389` becomes `010001018389`.

## Install the app

Go to **Settings → Apps → Install app**. Open **⋮ → Repositories** and add the following URL.

```text
https://github.com/TeddiO/northumberland-bins-collection-home-assistant
```

Refresh the app store if necessary.

Find **Northumberland Bins** and install it.

## Configure the app

On the **Configuration** tab, enter the 12-digit identifier in **uprn**, save and start the app.

## Sensors

Look in **Developer Tools → States** after the first lookup. Use these entity IDs in dashboards and automations.

| Entity | Date |
| --- | --- |
| `sensor.northumberland_next_bin_collection` | Next collection of any type |
| `sensor.northumberland_next_general_waste_collection` | General waste |
| `sensor.northumberland_next_recycling_collection` | Recycling |
| `sensor.northumberland_next_garden_waste_collection` | Garden waste |

The first sensor also has the address, collection list, lookup status, availability and any warning. All four have a `fetched_at` timestamp. A missing date is `unknown`. A failed lookup makes the sensors `unavailable`.

After Home Assistant Core restarts, the sensors return on the next lookup. Select **Refresh collections** to restore them sooner.

## Refresh collections

The app looks up collections on startup and every six hours after the latest lookup. To run a lookup yourself, open **Settings → Apps → Northumberland Bins → Open Web UI** and select **Refresh collections**.

For five minutes after each lookup, including failed attempts, **Refresh collections** reuses the last result.

## Upgrading from 1.0.x

Remove the old Northumberland REST entry or its dedicated `!include` from `configuration.yaml`, keeping any unrelated REST entries. Check the configuration and restart Home Assistant. The old direct URL on port 8080 no longer works in the HA app.

Update dashboards and automations to use the IDs above. For example, change `sensor.next_bin_collection` to `sensor.northumberland_next_bin_collection`.

## Troubleshooting

- If no collections appear, check the leading zero in the app configuration and confirm the dates on the [council website](https://bincollection.northumberland.gov.uk/postcode).
- If the status is `validation_required`, the council is asking for browser validation. Try refreshing later.
- If a sensor is missing, check the app log for API errors or a conflicting entity ID.
- If dates look stale, check the sensor's `fetched_at` timestamp and the app's **Log** tab.

## Standalone Docker

Without Supervisor, the server defaults to port 8080 and fetches on demand. Use `LISTEN_ADDRESS` or `-listen-address` to change the listener. The web page is at `/`, with JSON at `/collections` and a health check at `/health`. Keep the server on a trusted network because it exposes property details without authentication.

Automatic sensor publishing requires Home Assistant Supervisor.
