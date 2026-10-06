# Design system changes to send upstream

`docs/design_system/` mirrors the Claude Design export. A re-export overwrites it, so a change made
on the repository side survives only once the design project carries it too. This is the list of
those changes, kept outside the export tree so a re-export cannot overwrite it along with
everything else. Remove an entry once an export arrives that carries it.

| Change | Where in the repository | What the export does today |
| --- | --- | --- |
| A scrim click cancels every alert dialog variant, and Esc belongs to the dialog | `components/layout.md` § Alert dialogs, Dismissal | The kit's `ConfirmModal` already behaves this way; the contract never said so |
| The override lifts a protect label only: a hard block (unsupported, safety unknown) offers no override, protected or not | `components/layout.md` § Alert dialogs, Blocked | The contract and the kit treat any `blocked` as overridable when an `override` is passed |
| `--modal-w: 452px` and `--modal-icon: 36px` | `colors_and_type.css`, `tokens.md` § Modal tokens | The kit's `dialog.css` writes 452px and 36px |
| The phone sheet drops `align-self: stretch` | `web/src/styles/dialog.css`, `@media (max-width: 768px)` | The kit's `dialog.css` keeps it, which stretches the sheet to its 92vh cap and pins it to the top of the screen instead of the bottom |
| Activity `rel` strings floor against the dataset's 14:05 clock, as the console does: 11:20 "2h ago", 08:31 "5h ago", 07:12 "6h ago", 03:30 "10h ago" | `ui_kits/console/data.js`, the activity rows | Those four round instead: "3h ago", "6h ago", "7h ago", "11h ago" |
| The resource rows' Inspect icon button is named "Inspect", as `resources.md` names the action | `ui_kits/console/Resources.jsx`, the row actions and the images table | Its title and aria-label read "Inspect JSON" |
| A Compose container's parent crumb is prefixed with its project ("media / jellyfin"), recessive with a faint slash, as the workload card breadcrumbs it | `features/ui/containers.md` § Sticky Band; `ui_kits/console/ContainerDetail.jsx` crumb, `console.css` `.crumb-project` | The crumb shows the bare service name, and the contract shows the parent button only for a Swarm task |
| The standalone workload takes its container's name, "open-speed-test", as Runhold names every standalone workload | `ui_kits/console/data.js`, the workload, its container's `workload` and the maintenance run targets | It is "speedtest", a name no real Runhold can show for that container |
| The prototype keeps Density in `localStorage` under `runhold.density`, the console's key, so it is stored per browser as Appearance says | `ui_kits/console/App.jsx`, the density state | Density lives in React state only and resets to Comfortable on every load |
| The sidebar badges Dashboard, Workloads and Maintenance with their attention counts, warn or error, as `navigation.md` lists them; the count is in the button's name ("Dashboard, 8 items need attention") and the badge is `aria-hidden` | `ui_kits/console/App.jsx` attention counts, `Shell.jsx` Sidebar, `Workloads.jsx` exports `hasActiveRollback`, `console.css` `.warn-count.err` | Only Dashboard carries a badge, always warn, and its number is read as part of the name ("Dashboard 8") |
| The topbar health indicator is named "Controller status: Connected. Open details." ("Controller status: Controller unreachable. Open details." when lost), with a sibling sr-only `role="status"` `aria-live="polite"` span holding the same state, as the console does | `ui_kits/console/Shell.jsx` Topbar health indicator | Its name is "Controller connected" or "Controller unreachable", and nothing announces a state change |
| In the ≤1024px icon rail the demo state switch shows flask and dot only, centred like the nav items, and its title reads "Demo state — demo build only" | `ui_kits/console/console.css` ≤1024px and ≤768px `.demo-btn` media rules after the base rule, `Shell.jsx` DemoSwitch title | The labelled full-width button stays in the 44px rail, and its title reads "Demo state — UI-kit only" |
| The topbar user chip shows the role as `/api/me` returns it, "admin" (Runhold has two roles, viewer and admin), and its avatar initials are `aria-hidden` | `ui_kits/console/Shell.jsx` Topbar user chip | The role reads "Operator", a role Runhold does not have, and the initials "ro" are read before the name |
