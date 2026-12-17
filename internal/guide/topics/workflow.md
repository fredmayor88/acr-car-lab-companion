# How to work through a question

## Find the run

- `list_runs`, then `run_overview` of the run the player means. Use the file name exactly as `list_runs` gives it.
- The first question about a run reads and prepares it, and the first question that needs the model or a second run takes longer again: each can take 10 to 20 seconds. Later questions on the same run are quick. The last two runs are kept.
- An answer "Still calculating" asks for the same call again with the same arguments.
- Run files over 200 MB (about 20 minutes of driving) are not read. A question that needs more memory than the app gives is refused; questions about one run at a time still work.

## Ask the player first

- The road: dry, wet or snowy. `unused_grip`, the grip values and `shifts` take it as `road`; the game does not record it.
- The tyres, by the name the game shows. The tyre id FullSnow is "Snow (Studs)" in the game, and TarmacSnow is "Tarmac Snow". "Snow tyres with studs" fits both, so ask which.
- Whether something unusual in the run was on purpose: a slide, a spin, an early shift, a stop.

## The car and the setup

- Values from the model need the car and the setup that was driven. The game records neither the tyres nor which setup was on the car. The run file holds the setup that was selected on the page when the run was saved, and the setup check compares it with the run (topic `run-file`).
- Values from the model use the setup in `run_overview`. A setup named with the `setup` argument is used even when the check says it does not fit, and a setup the check could not judge is used too.
- When an answer names its setup in a field `setup`, pass that on with the values.

## Measure

- `list_measurements` without arguments gives only the ids, by group. With `group` or `search` it gives each value's unit, sign, meaning and what it needs. Read a value's meaning before you use it.
- A link is the correlation of two values, from -1 to 1. Two values can move together without one causing the other.

## Two runs

- In the rows of `compare_runs`, `s` and `other_s` are each run's stage time, as `corners`, `events` and `series` give it. `otherBehind_s` and each corner's `otherLost_s` are on the game's stage clock too. When both runs hold the stage's start, `otherBehind_s` is `other_s` less `s`. A run without the stage's start counts its `s` from its first record on the stage.
- When both runs hold the stage's start, `atStart` holds any time either car stood at the start with the stage clock running.

## Shifting too early or too late

- Ask for the road first, then call `shifts` with `road`. Upshifts are judged only on a dry road, on ground known to be tarmac.
- Read the summary per pair of gears first: `judged` says how many of its upshifts are judged, then how many were early, late, right at the limiter or with no clear difference. Then read the single shifts.
- Early and late compare the push of the driven wheels just after the shift with the push just before. Early: the next gear pushed clearly less (95 % or less). Late: it pushed clearly more (105 % or more), so the gear before was held too long.
- A shift that is not judged is not known. `notJudged` names the reason, and `reasons` explains it. It does not mean that the shift was right.
- The most common reasons: `throttle` (not at full throttle), `wheelspin`, `limiter` (the limiter cut the push before the lift), `nearLimiter` (the revs would have reached the limiter during the shift), `unsteady` (the result changes when the times measured move by 0.05 s), `loose` (loose ground) and `surface` (the road was not given as dry, or the ground is not known).
- One shift is not a habit. Look at the count for each pair of gears before you speak of a pattern.
- An early shift can be the driver's choice, for example on a slippery road for less push. Ask the player before you call it a mistake.
- Downshifts: `overLimit_pct` gives revs over the limit after the shift, `revsMatch_pct` the revs as the clutch began to close against what the new gear needed, and `effect` whether the driven wheels slipped as the clutch closed (or `effectNotJudged`, with a reason). The tool cannot tell whether a shift started a slide, nor judge the driver's timing.
- Heel and toe: `revsMatch_pct`, `throttlePeak_pct`, `throttleLead_s`, `slipFromShift_pct` with `effect`, and the brake fields bear on it, as the tool's note says. The brake pedal is recorded; the brake pressure is not. Who works the clutch, the player or the game, is not recorded either.

## Slides

- `events` gives each slide its `points` (the page's score), its `side`, its `corner`, its speeds and the pedals. `slidePoints` gives the stage's total, the page's sideways score. Slides under 1 point count in the total but are not listed.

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
