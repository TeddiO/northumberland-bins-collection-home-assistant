## 1.1.0

**Upgrading from 1.0.x, including 1.0.2? Your sensor IDs will change.** The app now publishes four sensor states automatically using your saved UPRN. The old REST URL on port 8080 no longer works.

1. Remove only the Northumberland Bins REST entry or its dedicated `!include` from `configuration.yaml`. Keep any other REST sensors.
2. Check your Home Assistant configuration and restart Home Assistant.
3. Open **Northumberland Bins → Open Web UI → Refresh collections**. Check **Developer Tools → States** for the new sensors.
4. Update your dashboard cards, automations and templates. Replace the `sensor.next_` prefix on the bin sensors with `sensor.northumberland_next_`. For example, `sensor.next_recycling_collection` becomes `sensor.northumberland_next_recycling_collection`.

After a Home Assistant Core restart, the sensors return on the next lookup. Use **Refresh collections** to restore them sooner.

### Other changes

- The app fetches dates on startup and every six hours. Manual refreshes use cached results during the five-minute cooldown.
- The app log shows when each lookup starts, what triggered it, how long it took and how many collections it found.
