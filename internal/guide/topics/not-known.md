# What is not known

"Not known" is an answer. Give the player the reason the tool gave, and do not fill the gap with a guess or with general knowledge presented as a measurement.

## Not in the data

- The road's surface (tarmac, gravel, snow, wet), the weather and the handbrake: the game does not send them. Wheels that nearly stop without the brake pedal are counted in the `events` note, not listed as lock-ups: whether the handbrake was pulled is not known.
- Which tyres were fitted and which setup was driven: see topic `run-file`.
- What a hit struck, and where on the body: the run holds only the push on the car (topic `hits`). In a run without the tyres' forces (`forcesRecorded` false in `run_overview`), a hit's side, speed change and force are not known either; the answer's note says why.
- Sent as 0 in every recording so far: tyre wear, dirt, the inner, middle and outer tyre temperatures, damage to the body and the suspension, brake pressure, ABS and traction control activity, turbo boost. `tyre.temperature` is the one tyre temperature the game sends.

## Calculated, but not given

These are not given: they could not be checked, or they are not worked out. The tools answer "not known" with the reason, and `list_measurements` gives each one's reason.

- `road.roughness`, `road.bumps`: the road under the wheels.
- `motion.cornerRadius`: the radius at each moment. `corners` gives each corner's radius.
- `tyre.squash`, `tyre.slipAngleFromMovement`, `tyre.gripCurve`, `axle.firstAtLimit`.
- `balance.steeringExcess`, `balance.steeringDelay`: steering against what the turn needs, and the delay from steering to turning.
- `weight.loadTransfer`: the load moved across each axle and its split into springs, anti-roll bars, stops, dampers and links.
- `suspension.damperSpeed`, `suspension.damperForce`, `suspension.bumpStopForce`, `suspension.antiRollBarForce`. `suspension.compressionSpeed` gives the spring's speed.
- `suspension.camberToRoad`, `suspension.toeWhileDriving`, `suspension.settlingTime`: not worked out. `suspension.wheelRateAtRest` belongs to the setup: `setup` gives it.
- `drivetrain.gearRatio`, `drivetrain.powerToRoad`, `drivetrain.loss`.

## Given, but an approximation

- `suspension.floorClearance` is the floor's height per axle and side, over the straight line between the places where that axle's two tyres touch the road. The ground between the wheels is not recorded. Where it lies under that line (a hole, a ditch), the floor has more room than the value says; where it lies above it (a ridge, a rock), it has less. So a value below 0 does not prove that the floor touched the ground, and a value above 0 does not prove that it was clear. It also comes out below 0 in hard braking and heavy landings, with nothing recorded touching.
- A hit's `peakForce` depends on the time between two records and can be higher in truth. A hit's side holds the friction too, so a wall at the car's side reads as left front or right front.

## Shifts and the limiter

- The limiter is the car data's red line. With the clutch closed and no gear change, the recorded revs stop within 1 % over it; they pass it only after a downshift, while the clutch closes. `events` lists no limiter hits. `shifts` says which upshifts came right at the limiter and which downshifts took the revs over it.
- What an early or late shift cost in seconds is not known. The judgement compares only the push just before and just after the shift.
- No ideal shift revs are given as a number. `shifts` only names the pairs of gears where the gear below pushes harder right up to the limiter.
- A shift that is not judged may have been early, late or right: the records do not tell which.

## The game's model

- How the game turns its tyre data into a force: not read from the game's program.
- The rule by which the game moves the limit slip angle: not known. So the slide share and grip used in percent are not known on wet and snowy roads; unused grip there uses the run's own highest force (topic `grip`).
- Which surface each of the tyre data's surface entries stands for: not known.
- How the game's differential shares the engine's force between the wheels: not in the model.
- Never checked in the running game: the dampers, the static camber, the anti-roll bars in motion, and the bump stop's force between 70 % and 85 % of its length.
- Whether the steering's ±100 % is the full lock: not known.
- Everything was measured on game version 0.7. A newer version can move a value or change a sign, and the tools would not notice.

## Limits of the corner list

- A corner is a piece of the driven path that turns by at least 30 degrees with a radius of 400 m or less. Gentler bends are not corners.
- A bend with a spin in it, or where the car stands (under 5 km/h), is left out: such a path is no road's. The answers name each bend left out.
- A corner cut by the stage's start or finish has no length and no turn in degrees; its speeds cover only the part inside the stage.
