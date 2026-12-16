# How to work through a question

## Find the run

- `list_runs`, then `run_overview` of the run the player means. Use the file name exactly as `list_runs` gives it.
- The first question about a run reads and prepares it, and the first question that needs the model or a second run takes longer again: each can take 10 to 20 seconds. Later questions on the same run are quick. The last two runs are kept.
- An answer "Still calculating" asks for the same call again with the same arguments.

## The car and the setup

- Values from the model need the car and the setup that was driven. The game records neither the tyres nor which setup was on the car. The run file holds the setup that was selected on the page when the run was saved, and the setup check compares it with the run (topic `run-file`).
- Values from the model use the setup in `run_overview`. A setup named with the `setup` argument is used even when the check says it does not fit, and a setup the check could not judge is used too.
- An answer whose numbers come from the model names its setup in a field `setup` (name, source, check, brake bias) when the setup was named, when its check is not "fits", or when its brake bias does not fit. Pass that on with the values.
- A default setup and one of the player's own can have the same name. The answer then says which one was taken; `own` set to true takes the player's.

## Measure

- `list_measurements` without arguments gives only the ids, by group. With `group` or `search` it gives each value's unit, sign, meaning and what it needs. Read a value's meaning before you use it.
- A link is the correlation of two values, from -1 to 1. Two values can move together without one causing the other.

## Two runs

- In the rows of `compare_runs`, `s` and `other_s` are each run's time from its own stage start, as `corners`, `events` and `series` give it. `otherBehind_s` and each corner's `otherLost_s` are on the game's stage clock. The two can differ by about 0.1 s over a stage, and by more for a run without the stage's start.
- `atStart` holds any time either car stood at the start with the stage clock running.
- The answer says the cars differ only when that is known.

## Before naming a cause

- Look at several measurements in the same place before you name a cause. One number alone is a description, not a cause.
- Look at what the driver did there too: `driver.throttle`, `driver.brake`, `driver.steering`, `driver.gear`.
- A corner with a hit or a landing in it was not driven cleanly: its speeds are not those of a clean corner.

## Writing the answer

- Name the run, the place (corner, distance or time) and the numbers with their units.
- Keep three things apart: what the tools measured; what the model says about cause and effect (from this guide); your own opinion. Label the opinion as yours.
- A setup change or a change of driving is your own opinion. The tools do not say what to change.
- "Not known" is an answer. Give the player the reason the tool gave.
- An answer that holds a note says something left out or uncertain: pass it on when it matters.
