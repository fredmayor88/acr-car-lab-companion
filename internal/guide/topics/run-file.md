# The run file

## What is recorded

- While a stage is driven, the game sends its live data about 333 times a second. A run file keeps these records of the player's own driving: no pause, no result screen, no replay of the game. A pause is cut out, so the run's time skips it.
- Each record holds the game's own values: pedals, steering, gear, revs, speed, g-forces, rotation speeds, pitch, roll, and per wheel the load, tyre pressure, wheel speed, spring compression and where the tyre touches the road. Values the game sends that were not 0 in every record are kept too: the tyres' forces along and across, slip ratio, slip angle and aligning torque, tyre and brake disc temperatures, the brake bias, the air and road temperature, and whether the engine runs.
- The file also holds: the car name and the track name the game sends, the start time, the game's stage clock, the version of the app that recorded it, and the setup selected on the page when the run was saved, with the tyres chosen there.
- `list_measurements` marks each value: source "game" is the game's own value; source "calculated" is worked out by the analysis.

## What is not recorded

- The road's surface, the weather and the handbrake: the game does not send them.
- Which tyres are fitted: the game's tyre name field is empty. The tyres in the file are the page's choice, not a recording. In `run_overview`, `tyresForSurface` and `modelUses` are the tyres the page picks for the setup's surface, never the tyres fitted; `forcesRecorded` says only whether the file holds the tyres' forces and slip.
- Which setup was driven: the setup in the file is the one selected on the page. The setup check compares it with the run.
- Tyre wear, dirt, damage, brake pressure, ABS and traction control activity, turbo boost and the inner, middle and outer tyre temperatures: the game sends 0 for them in every recording so far.

## The setup check

- At the settled end of a standstill, the check compares the springs, the adjuster rings and the anti-roll bars of the setup with the spring compression the run recorded. It cannot see the dampers, camber or toe.
- It also compares the brake bias recorded at the stage's start with the setup's Front Bias. A difference of more than half a step means another setup was driven. When only the bias differs, the springs, rings and bars fit, and the model values are still given.
- The player can move the brake bias during a stage with keys the game lets them assign. When the bias moved, the check's `brakeBiasInStage` gives each value and the stage time it was set.
- The setup check reads the whole run file, as its standstill can lie before the start.
- The check also refuses a setup when, with it, a wheel would be past the travel the setup allows in too many records.
- Without a long enough standstill the check gives no verdict.
- When the check refuses the setup saved with the run, there are no model values; the answer says why. A setup named with the `setup` argument is always used, and the check's result for it is in the answer.

## Calculated values

- Values marked "model" in what they need come from the car's data and the setup: the wheel travel, room to each stop, stop contact, spring force, wheel rate, the damper's fast range. The wheel travel is worked out from the recorded spring compression through the car's suspension geometry; with the setup that was driven it is exact to 0.1 mm.
- A wrong setup moves every model value. A run with a car the app does not know still opens: the recorded values work, and the values that need car data say why they are missing.

## The stage

- Every answer covers the stage only, from the start line to the finish. What was recorded before the start and after the finish is in no statistic, list or series.
- Every time in an answer is the stage time of the game's clock, the time the player sees.
- The stage's start and finish come from the game's stage clock. When the run holds more than one attempt, the last finished attempt counts, else the one whose clock rose most, and the answer's note says so.
- A run without a stage clock, or with one that never runs, is taken whole from its first record, and the answer says so. Its times are the recorded time from its first record. A run that does not hold the stage's start counts the same way from its first record on the stage.
- The stage time is the time the game's clock showed at the finish.

## Older files

- Runs saved before the run file kept the tyres' forces and slips have no `tyre.slipRatio`, `tyre.slipAngle`, `tyre.forceAlong` or `tyre.forceSideways`. Every value that needs them answers "not known" for that run, with the reason. Their hits are found from the push up on the car alone (topic `hits`).
- Runs saved before the app sent the stage clock have no stage start: see above.
- A file of an older page can hold a setup that lacks some of the car's settings. Such a setup is refused, never filled in from a default.
