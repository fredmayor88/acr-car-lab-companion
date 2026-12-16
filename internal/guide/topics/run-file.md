# The run file

## What is recorded

- While a stage is driven, the game sends its live data about 333 times a second. A run file keeps these records of the player's own driving: no pause, no result screen, no replay of the game. A pause is cut out, so the run's time skips it.
- Each record holds the game's own values: pedals, steering, gear, revs, speed, g-forces, rotation speeds, pitch, roll, and per wheel the load, tyre pressure, wheel speed, spring compression and where the tyre touches the road. Values the game sends that were not 0 in every record are kept too: the tyres' forces along and across, slip ratio, slip angle and aligning torque, tyre and brake disc temperatures, the brake bias, the air and road temperature, and whether the engine runs.
- The file also holds: the car name and the track name the game sends, the start time, the game's stage clock, the version of the app that recorded it, and the setup selected on the page when the run was saved, with the tyres chosen there.
- `list_measurements` marks each value: source "game" is the game's own value; source "calculated" is worked out by the analysis.

## What is not recorded

- The road's surface, the weather and the handbrake: the game does not send them.
- Which tyres are fitted: the game's tyre name field is empty. The tyres in the file are the page's choice, not a recording.
- Which setup was driven: the setup in the file is the one selected on the page. The setup check compares it with the run.
- Tyre wear, dirt, damage, brake pressure, ABS and traction control activity, turbo boost and the inner, middle and outer tyre temperatures: the game sends 0 for them in every recording so far.

## The setup check

- At the settled end of a standstill, the check compares the springs, the adjuster rings and the anti-roll bars of the setup with the spring compression the run recorded. It cannot see the dampers, camber or toe.
- It also compares the recorded brake bias with the setup's Front Bias. A difference of more than half a step means another setup was driven. The bias does not change the suspension values.
- The check also refuses a setup when, with it, a wheel would be past the travel the setup allows in too many records.
- A refused setup gives no model values. The answer says why, and the `setup` argument names the setup that was driven.

## Calculated values

- Values marked "model" in what they need come from the car's data and the setup: the wheel travel, room to each stop, stop contact, spring force, damper speed. The wheel travel is worked out from the recorded spring compression through the car's suspension geometry; with the setup that was driven it is exact to 0.1 mm.
- A wrong setup moves every model value. A run with a car the app does not know still opens: the recorded values work, and the values that need car data say why they are missing.

## The stage

- The stage's start and finish come from the game's stage clock. When the run holds more than one attempt, the last finished attempt counts, and the answer's note says so.
- A run without a stage clock, or with one that never runs, is taken whole from its first record, and the answer says so.
- The stage time is the time the game's clock showed at the finish.

## Older files

- Runs saved before the run file kept the tyres' forces and slips have no `tyre.slipRatio`, `tyre.slipAngle`, `tyre.forceAlong` or `tyre.forceSideways`. Every value that needs them answers "not known" for that run, with the reason.
- Runs saved before the app sent the stage clock have no stage start: see above.
- A file of an older page can hold a setup that lacks some of the car's settings. Such a setup is refused, never filled in from a default.
- A file saved before the page knew a setup's surface holds an empty surface; the surface is then found from the setups list, the stage name, or the car's first default setup.
