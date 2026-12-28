# Odometer-Based Preventive Maintenance Planner

Service schedules by kilometres and by time, whichever comes first. Odometer-based due alerts with projected due dates, a full service history per vehicle, maintenance cost per vehicle and per kilometre, and a certificate-of-fitness tie-in for Indian transport vehicles.

Part of **[Open MSME](https://sreenivas-sadhu-prabhakara.github.io/openmsme/)**, free open-source tools for micro and small businesses in India and the Philippines. Explainer page: https://sreenivas-sadhu-prabhakara.github.io/odometer-based-preventive-maintenance/

## What it does

- **Schedules by km and by time.** Each task on a vehicle (oil, brakes, tyres, filters, greasing...) repeats every N km, every N months, or both, whichever comes first. Each task has its own warning distance and warning period.
- **Odometer-based due alerts.** Type in odometer readings. The due board lists every task across the fleet, worst first: overdue, due soon, no data, within interval. Readings that would run the odometer backwards are refused.
- **Projections.** Km per day from the readings in a trailing window (90 days by default) projects when each km limit will be reached. A projection inside the warning period moves the task to *due soon* early.
- **Service history.** Each visit records date, odometer, tasks done (each restarts its interval), work, workshop, parts and labour, and whether it was an unplanned breakdown. Exports as CSV.
- **Cost per vehicle.** Spend per vehicle for any period, km run from the odometer, cost per km, and the breakdown share. INR and PHP are totalled separately.
- **Fitness tie-in (IN).** For transport vehicles that need a certificate of fitness: expiry status, and the maintenance that falls due before the certificate does, so it can be done before the test.

## Who it's for

Small fleet owners: trucks, buses, LCVs and pickups, jeepneys, tricycles. Owners who maintain vehicles only when they break down and have no service history per vehicle.

## The named rules it implements

| Rule | What the tool does with it |
|---|---|
| Motor Vehicles Act, 1988, s. 56 (India): a transport vehicle is not deemed validly registered without a certificate of fitness | Per-vehicle "needs a certificate of fitness" flag, expiry tracking with a reminder lead, and the list of scheduled maintenance due before the expiry |
| Central Motor Vehicles Rules, 1989, rule 62 (India): validity of the certificate of fitness | For a vehicle marked as an Indian transport vehicle, suggests an expiry from the renewal date: 2 years for a new vehicle (clause (a)), on renewal 2 years up to 8 years old on that date and 1 year for an older one, with the date of first registration deciding. Without that date it suggests nothing. It suggests nothing for a private (non-transport) vehicle, whose periods [G.S.R. 349(E)](https://egazette.gov.in/WriteReadData/2026/272469.pdf) put in clauses (e) and (f), or for a Philippine vehicle. Clause (b), in [G.S.R. 663(E), 12 September 2023](https://egazette.gov.in/WriteReadData/2023/248660.pdf), which restates G.S.R. 272(E) of 5 April 2022; [G.S.R. 349(E), 8 May 2026](https://egazette.gov.in/WriteReadData/2026/272469.pdf) left it unchanged. E-rickshaws and e-carts: 3 years on renewal, clause (ba), read only in an [older consolidated copy](https://indiankanoon.org/doc/21520809/). Checked 22 December 2026. The date on the certificate wins |
| Philippines | No rule encoded. Philippine vehicles get schedules, history and costs in pesos |

## Install and run

Go 1.25 or later. Standard library only.

```sh
go build -o odometer-based-preventive-maintenance .
./odometer-based-preventive-maintenance                     # http://127.0.0.1:8080/
./odometer-based-preventive-maintenance -addr 127.0.0.1:8157 -data ~/fleet.json
```

Checks:

```sh
gofmt -l .        # prints nothing
go vet ./...
go test ./...
```

Layout: `main.go` (flags), `server.go` (stdlib JSON API and the embedded `web/` UI), `store.go` (one JSON file, atomic owner-only writes), `internal/fleet/` (pure logic and tests), `docs/` (the Pages explainer).

## Scope and accuracy

- **Starting schedules are indicative** round numbers, not manufacturer intervals. Edit every interval to match the owner's manual.
- **No telematics.** No GPS, OBD or fuel-card feed. Projections are only as good as the readings typed in. An odometer replacement or rollover is not modelled: a lower reading is refused.
- **Money** is integer paise or centavos, parsed from decimal text with at most two places. Cost per km is rounded half up to a whole paisa or centavo.
- **A fitness expiry worked out here is a suggestion.** The date printed on the certificate always wins. Rule 62 does not say on which day the age is counted; this tool counts it to the renewal date. For a renewal dated before 5 April 2022 it suggests nothing, because that certificate has run out by now. Up to December 2026 this tool suggested 12 months for every vehicle: a data file from then keeps that figure until you press *Use the vehicle's age instead*, and no recorded expiry changes. The tool does not know what a testing station inspects. It only lists your own scheduled tasks due before the expiry.
- **Not modelled:** parts inventory, tyres by serial number, fuel, drivers, permits other than the fitness certificate, Philippine registration or inspection rules.
- Decisions made while building: a task is *overdue* once the km limit is passed or the day after the due date (on the due date it is *due soon*). With no service logged, intervals count from a "last done" baseline you can enter, otherwise from the first odometer reading. Deleting a schedule keeps past history entries, which store the task names.
- Data stays on your machine in one JSON file. The tool makes no outbound network calls.

MIT licensed.
