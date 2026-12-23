# UwU Alerts Local

> [!WARNING]
> **Unsigned Windows app · What to expect on first launch**
>
> We built and tested this pre-release from the public source. Windows may show **Unknown publisher** or **Windows protected your PC** because the EXE is unsigned and new. A [SmartScreen reputation warning](https://learn.microsoft.com/windows/apps/package-and-deploy/smartscreen-reputation) alone does not mean malware was detected. Follow the verification steps below before opening the app.
>
> Built with **Astra 6.3** using data from **UwU Alerts**. Live market prices come from Universalis.

**[Download UwUAlerts.exe for Windows x64](https://github.com/PyNoki/UwU-Alerts-Local/releases/download/v0.1.0-dev.10/UwUAlerts.exe)** · [v0.1.0-dev.10 pre-release notes and checksum](https://github.com/PyNoki/UwU-Alerts-Local/releases/tag/v0.1.0-dev.10)

**UwU Alerts Local** tracks Final Fantasy XIV market board undercuts and target prices on your Windows PC. Download just the EXE. It includes the dashboard, SQLite database engine, sounds and help guide. It creates your own profile when you first open it.

**Upgrading from v0.1.0-dev.9 or earlier?** Install this update manually. Older builds may miss update checks and announcements after the repository rename. Verify the new EXE below, quit the running app from the tray, then replace the old EXE and reopen it. Your watchlist and settings stay in your local profile.

## Download and run on Windows

1. On 64-bit Windows 10 or 11, download **UwUAlerts.exe** from this repository’s Releases page. You only need the EXE, a modern browser and internet access. No installer, game plugin, separate runtime or database setup is required.
2. In the folder where you saved the EXE, open PowerShell and [check the file](https://learn.microsoft.com/powershell/module/microsoft.powershell.utility/get-filehash) with this command.

   ```powershell
   Get-FileHash -Algorithm SHA256 -LiteralPath .\UwUAlerts.exe
   ```

   The SHA-256 for **v0.1.0-dev.10** is `E686620A8B8498AB8CEA5AF25E9245391C8D3864EBA7C3800D435B3A05F3C107`. If it differs or your antivirus reports a threat, stop and leave the file closed.
3. Double-click **UwUAlerts.exe**. If [SmartScreen identifies an unrecognized app](https://learn.microsoft.com/windows/apps/package-and-deploy/publish-first-app), select **More info**. If the file matches, you trust the source and Windows offers **Run anyway**, select it to launch. Leave Windows security protections enabled.
4. The dashboard opens in your browser. Look for the pink cat in the system tray to reopen it later. Open **Help** for step-by-step setup and troubleshooting.

## Set up alerts

1. For undercuts, select a world. Enter every retainer name on that world, one per line or separated by commas. Use **Retainers** to add other worlds. To shop without a retainer, go straight to **Price snipe alerts**.
2. Choose **Add an item**. Search by English name or item ID. Choose a quality filter and enable undercut alerts, a maximum unit price, or both.
3. Find your price in the colored badge. **Ahead of you** counts distinct rival retainers and all units listed below your price. Expand the watch for each cheaper stack, its unit price and quantity. **Alerts** keeps your most recent 200 notifications.

Closing your tab leaves monitoring active. Reopen the dashboard from the tray or run the executable again. Use **Settings → Stop app** or **Quit UwU Alerts** in the tray to exit. Monitoring pauses when your computer sleeps, loses internet access or the app closes.

## Find answers in the app

Open **Help** using the question mark in the top bar. Search the questions and answers, choose a topic, or expand several answers at once. Links take you directly to the relevant dashboard page. The guide ships with the executable and works without internet while the app runs. Searches stay in the browser. Use **Send feedback** at the end of the guide to find Discord and GitHub support.

## Compare your listings

The watchlist shows the first undercut stack by ascending price, or your cheapest stack if none is undercut. Expand a row to select another stack. Its gold price badge and totals update together. If two retainers offer 600 units at 73 gil and 1,000 at 74 gil, a 75-gil listing has two retainers and 1,600 units ahead. If one retainer posted both stacks, the count is one retainer and 1,600 units. Retainer names identify sellers on each world. The game does not reveal how many players own them.

## Shop with price snipe alerts

1. Open **Price snipe alerts → Add snipe** or switch tabs during **Add an item**. You can shop for the same item you sell.
2. Choose an item and quality, a maximum price per unit and a minimum quantity. Select **Combine quantities across matching stacks** if several cheaper stacks on one world can satisfy your order.
3. Choose **World**, **Data center** or **Region** and select one or more locations. Filter by name or use **Select shown**. The count shows how many worlds your selection covers. Only the active targeting mode is saved.
4. Save the rule. Expand its row to compare prices, qualifying units and upload times on each world. Matches sort by the best qualifying unit price. You can change the search, pause it or remove it independently of your watchlist.

The app shares market checks between snipes and undercut watches. Your own listings are excluded on worlds where you registered retainers. Each world must meet the quantity rule independently. The Alerts page records each new match. Multi-world snipes group sound, Windows and Discord notifications for matches less than a minute apart. These use the **Price target alerts** settings. Broad searches take longer to scan.

## What triggers an alert?

- A watch applies to every world where you added retainers. Retainer names are matched within each world, ignoring case and surrounding spaces. Each matching stack is compared against other sellers. Your own retainers never compete with each other. A tie does not trigger an alert.
- When your retainers list at 100 and 120 gil and a rival lists at 110, only the 120-gil listing is undercut. New undercuts and lower rival prices generate one alert per affected retainer per check.
- A price target is inclusive. At 50 gil with a minimum of 10 units, stacks of 4 and 6 priced at 50 qualify only when **Combine quantities** is enabled. Prices exclude your own listings. You can set a price target without listing the item yourself.
- A price notification appears when a rule first qualifies, then again after it stops qualifying and qualifies anew. Changing a rule, resuming a paused watch or changing retainers on the world can start a new comparison.
- **Last upload** is the age of the crowdsourced market data. **Last checked** is when your app read it. A missing listing may still be in the game. The app does not infer a sale.

## Choose how to get notified

Open **Settings → Local notifications**. Undercuts and price targets have separate sound, Windows toast and dashboard popup controls. Both default to **Bubble hop** at 55% app volume and a dashboard popup. Windows toasts are off until you enable them.

- Pick from 30 built-in sounds in six groups. **Preview** plays the selected sound. **Test alert** tries the selected channels without changing your history or sending anything to Discord. Click **Save notifications** to keep your choices.
- Sound and Windows toasts work while the app runs in the tray with the browser closed. Windows notification permissions and Do Not Disturb can suppress a toast. The app volume slider leaves system volume unchanged.
- The dashboard updates automatically. New alerts can pop up in a visible tab, and the **Alerts** page keeps the most recent 200 entries even with every notification channel disabled. Alerts arriving together can share a sound and toast.

## Send alerts to Discord

Use **Settings → Discord webhooks → Add webhook** to name up to 20 destinations. Create a webhook in a private Discord channel, copy its URL and choose which alerts to send there. **Price alerts** includes price snipes. Turn off both alert types to mute a destination.

Choose **Save & test** when adding or editing a webhook, or **Send test notification** beside a saved destination. Confirm **Send test message** to post a single message to that channel, even when muted. The test leaves out retainer names and prices. Canceling the test keeps your saved settings.

**Watchlist delivery** defaults to **Global**. Each watch sends alerts to all webhooks that accept that alert type. The watch form hides the channel selector in this mode.

Choose **Set up per watch → Open Watchlist** to select individual channels. Add or edit a watch and select a saved **Discord webhook**. That choice covers all retainer worlds for the item. Leave it blank to skip Discord while keeping local alerts. Each channel’s alert types and mute setting still apply. Independent **Price snipe alerts** continue going to every webhook enabled for price alerts.

Switching back to **Global** preserves individual choices for later. Removing a webhook clears its assignments. Changing delivery alone keeps the current market comparison and alert history.

An existing webhook becomes **My Discord** and keeps its alert choices. Leave the URL blank when editing to reuse the saved one. Windows encrypts URLs for your user account. The dashboard shows only destination names after saving.

## Check the scanner

Choose **View logs** at the top of the dashboard. **Live feed connected** requires a reply from Universalis. **Socket heartbeat** shows the last confirmed response. **Watched market update** shows when a change for a subscribed item and world last arrived. A quiet market can have a fresh heartbeat without a recent update. If the connection drops, scheduled checks continue while the app reconnects.

Request and failure counts cover the current session. One request can serve multiple items and rules. The log keeps the latest 500 entries across restarts, with separate results for undercuts, price alerts and snipes. Use **Failures and retries** to narrow the list, then filter by item, activity, region, data center or world. Each row shows the request duration, HTTP status, upload age and retry delay when available.

**Pause view** freezes the list while the scanner continues. **Export JSON** saves all matching entries across every page. The file includes market names, locations, prices and rule details. It excludes retainer names and Discord webhook URLs.

## Market freshness

When a live update arrives, the app schedules a check for that item and world. If the listings lag behind the reported upload, it checks other Universalis views after about 3 seconds and then another 8 seconds. The app also cross-checks older initial results and manual refreshes. It keeps the newest complete upload it has accepted across restarts.

With a live connection, routine checks run about every 30 seconds for recently updated markets and every 60 seconds for quieter ones. Without a live connection they run about every 15 and 45 seconds respectively. The app limits market requests to two per second and backs off on service errors. Large watchlists may take longer. Alerts depend on someone uploading market data and Universalis making the listings available.

## Data and connections

The dashboard listens on the local loopback address only. Other programs on the same PC can access that local service. SQLite keeps the profile, alerts and most recent comparisons under `%LOCALAPPDATA%\UwU Alerts`. Use a separate Windows account for a separate default profile. Keep this directory private.

- [Universalis](https://docs.universalis.app/) receives world and item IDs. The app checks only watched markets, in groups of up to 10 items per world. It subscribes to [live updates](https://github.com/Universalis-FFXIV/Universalis/blob/v2/docs/design/realtime.md) for up to 200 item/world pairs. A live event triggers a fresh check. The app checks again periodically to cover missed events. Larger watchlists or a disconnected feed use scheduled checks. The first build supports 40 retainers and 100 items.
- [XIVAPI](https://v2.xivapi.com/docs/guides/search/) receives your item search. The world picker is bundled. No game plugin, account or developer key is needed.
- **Discord** is optional. Alerts may include retainer names and prices visible to the selected channels. Keep each webhook URL private and remove the webhook in Discord if exposed.
- **GitHub** supplies release checks and the admin inbox on startup by default. Disable these checks in Settings or use **Check now**. A newer stable release gets a link to the [release page](https://github.com/PyNoki/UwU-Alerts-Local/releases). Quit the app and replace the executable when ready. The app does not run downloaded code automatically.
- **Feedback** opens the UwU Alerts Discord invite or the [GitHub issue form](https://github.com/PyNoki/UwU-Alerts-Local/issues/new). Nothing is posted automatically.

## Build on Windows

With a current Go 1.27 toolchain, run these commands from the repository directory in PowerShell. The first build requires internet access to download modules and the icon compiler.

```powershell
$env:CGO_ENABLED = '0'
go generate .
go test ./...
go vet ./...
go build -trimpath -buildvcs=false -ldflags="-H=windowsgui -w -s" -o dist/UwUAlerts.exe .
```

Use `-data <folder>` for an isolated profile, `-no-browser` for tray-only startup or `-headless` for a local server without a tray icon. The default port is 17458. When it is busy, the app chooses a free port and records it in the profile’s `port.txt`.

The normal tests use fixtures and mock services. Set `UWU_TEST_LIVE=1` to include public search, GitHub and market checks, or `UWU_TEST_EVENTS=1` to wait for a live market event. Tests never send a Discord message.

## Publish an admin notice

Add a plain-text entry to [announcements.json](announcements.json) on the default branch. Use a unique ID for each new notice. The date and a link to this repository’s releases are optional. An empty array clears the feed.

```json
[
  {
    "id": "watchlist-tip",
    "title": "Checking prices across worlds",
    "body": "Add another world under Retainers to apply your existing watchlist there."
  }
]
```

New releases use stable version tags such as `v0.1.0`. Set the matching version in `models.go` before building. Attach the Windows executable to the release. The inbox also displays the latest release notes.
