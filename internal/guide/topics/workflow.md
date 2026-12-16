# How to work through a question

## Find the run

- `list_runs` gives the saved runs: file name, car, stage, date, stage time, setup name. Use the file name as it is.
- `run_overview` gives the stage, time, distance, car, tyres, setup name, the setup check, the corners, the counts of events, and which measurements this run lacks and why.
- The first question about a run prepares it: about 15 s for a stage of about 3.5 minutes. The last two runs are kept. An answer "Still calculating" asks for the same call again with the same arguments.

## The car and the setup

- Values from the model need the car and the setup that was driven. The game records neither the tyres nor which setup was on the car. The run file holds the setup that was selected on the page when the run was saved, and the setup check compares it with the run.
- When the setup saved with the run does not fit the recording, the model values are not known. Ask the player which setup was driven, and name it with the `setup` argument: a default setup, or one of the player's own from the game's save file.
- Both Delta S4s send the same car name. When a name fits more than one car and nothing in the run decides it, the tools ask for the `car` argument.

## Find the places

- `corners` lists the corners: entry, lowest and exit speed, radius, length, place, and with one corner its phases: braking, entry, middle, exit.
- `events` lists jumps, landings, stop contact, bottoming out, hits, slides, lock-ups, wheelspin, spins, stalls, steering reversals and gear changes, each with its time, distance and place.
- `unused_grip` lists the places where both axles stayed far from their limit slip (topic `grip`).
- Every place has x and y in metres seen from above, its distance and its time. `series` with `motion.positionX` and `motion.positionY` gives the path, if a map is wanted.

## Measure

- `list_measurements` gives each value's id, unit, sign, meaning, and what it needs. Search it by group or by a word.
- `measure` takes `values` (up to 10 ids), `where` (conditions joined with "and"), `groupBy` (a value in steps, or gear, corner or phase), `range` (time, distance, or a corner and phase) and `stats` (mean, median, spread, min, max, p10, p90, share, link).
- A link is the correlation of two values, from -1 to 1. Two values can move together without one causing the other.
- `series` gives values over time or distance, at most 500 points, with each step's lowest and highest.
- `compare_runs` gives two runs of the same stage side by side: time gained or lost at each point, and any measurement.

## Before naming a cause

- Look at several measurements in the same place before you name a cause. One number alone is a description, not a cause.
- Look at what the driver did there too: `driver.throttle`, `driver.brake`, `driver.steering`, `driver.gear`.
- A corner with a hit or a landing in it was not driven cleanly: its speeds are not those of a clean corner.
- Values from the model use the setup in `run_overview`. A setup named with the `setup` argument is used even when the check says it does not fit, and a setup the check could not judge is used too: pass the check's result on with the values.

## Writing the answer

- Name the run, the place (corner, distance or time) and the numbers with their units.
- Keep three things apart: what the tools measured; what the model says about cause and effect (from this guide); your own opinion. Label the opinion as yours.
- A setup change or a change of driving is your own opinion. The tools do not say what to change.
- "Not known" is an answer. Give the player the reason the tool gave.
- An answer that holds a note says something left out or uncertain: pass it on when it matters.
