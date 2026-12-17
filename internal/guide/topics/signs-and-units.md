# Signs, units and wheel order

## Wheels and axles

- A value per wheel comes in the order fl, fr, rl, rr: front left, front right, rear left, rear right.
- A value per axle comes as front, rear. A value per car is one number.
- `list_measurements` says for each value whether it is per car, per axle or per wheel.

## How answers are written

- An answer's key is the id and its unit: `motion.speed` in km/h is `motion.speed_kmh`. Unit words in keys: pct (%), kmh, g, degps (°/s), deg (°), N, Nm, psi, C (°C), rpm, m, s, mm, mps (m/s), mmps (mm/s), kNpm (kN/m), pctps (%/s). A value without a unit has the id alone.
- Numbers keep at most 4 significant digits. Times and distances of a range are to 1 ms and 0.1 m.
- Time and distance count from the stage's start. Times are the stage time of the game's clock. Nothing before the start or after the finish is in an answer. A run without the game's stage clock, or without the stage's start, counts from its first record, and the answer says so.
- The game sends a record every 3 ms, about 333 a second.
- A value that is 100 or 0 (such as `tyre.inAir`, `suspension.onBumpStop`, `driver.pedalOverlap`) has as its mean the share of the time in percent.
- `share` gives the time in percent of the range, and with a grouping also in percent of the group.
- `motion.slideAngle` goes round (a car moving backwards is at 180°): its statistics are taken by direction.

## Signs

Left and right do not share one sign rule. Read the sign of each value in `list_measurements`. The main ones:

| Value | Positive |
| --- | --- |
| `driver.steering` | steering to the right |
| `motion.yawRate` | turning to the left |
| `motion.gSideways` | the path bends to the left |
| `motion.gAlong` | speeding up |
| `motion.gVertical` | pushed upwards; 0 at rest, -1 in free fall |
| `motion.roll`, `motion.rollToRoad` | left side down |
| `motion.pitch`, `motion.pitchToRoad` | nose up |
| `motion.slideAngle` | the car moves to the right of where it points |
| `tyre.slipAngle` | the tyre moves to the right of where it points (this pushes the car to the left) |
| `tyre.forceSideways` | pushes the car to the left |
| `tyre.aligningTorque` | the opposite sign of `tyre.forceSideways` |
| `tyre.forceAlong` | pushes the car forwards (driving); negative is braking |
| `tyre.slipRatio` | wheelspin; negative is locking, -100 is locked |
| `balance.frontMinusRearSlipAngle` | the front axle slips at the larger angle |
| `weight.leftMinusRight` | more load on the left tyre |
| `drivetrain.wheelSpeedDifference` | the left wheel turns faster |
| `drivetrain.axleSpeedDifference` | the front wheels turn faster |
| `suspension.wheelTravel` | the wheel up against the body (compressing) |
| `suspension.compressionSpeed` | compressing |
| `suspension.toBumpStop` | room left; negative is pressed into the stop |
| `road.slopeAlong` | uphill |
| `road.slopeAcross` | the road falls to the car's left |
| `road.crest` | a crest; negative is a dip |
| `driver.gear` | 1 is first gear, 0 neutral, -1 reverse |
| `driver.clutch` | 100 engaged, 0 open |

## Units of note

- `driver.steering` is in percent of the game's own scale: 100 % turns the front wheels by about 21 to 35 degrees, by car.
- Temperatures are in °C. Tyre pressure is in psi. Forces are in newtons, loads included.
- `motion.positionX` is positive to the right on the map and `motion.positionY` up the map, in metres from the game's own zero, seen from above.
- `road.height` is the game's height from its own zero: only its changes mean something.
- `tyre.load` includes the wheel's own weight; 0 or less is a wheel in the air.
