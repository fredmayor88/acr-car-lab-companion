# The physics model

The model is the site's model of the game's suspension and tyres, read from the game's files and its program (game version 0.7) and checked against recorded runs where a recording can show it. The model explains cause and effect in the suspension; it does not simulate a run.

## Geometry (kinematics)

- Each corner's suspension is the game's own: its points, rods and joints, in metres from the wheel centre at the design position.
- The model solves that geometry for each wheel travel: the spring's and the damper's length, so the motion ratio (spring movement per wheel movement), and the camber and toe at that travel.
- The wheel travel is not recorded. It is worked out from the recorded spring compression through this geometry.
- Two cars have a live rear axle (Alfa Romeo GTA, Lancia Fulvia): each rear wheel's travel comes from both springs.

## Springs

- Spring compression = the spring's design length less its length now, plus the adjuster ring. The force is (K + 0.5 × ProgressiveK × x) × x, with x the compression and K the setup's Spring Stiffness. A slack spring pushes 0 and never pulls. Only the Mini has a ProgressiveK.
- The adjuster ring is a spring seat: it moves neither the damper nor the stops. The travel between the stops is the same for every ring; the ring changes only where the car rests in it.
- At the same compression a larger K gives more force; under the same load a larger K compresses less.
- The rate at the wheel is the spring's rate times the motion ratio squared, plus a stop's stiffness while it touches; `suspension.wheelRate` has no value while a stop touches. The ride frequency is the square root of the wheel rate over the sprung mass, over 2π.
- This is the best-checked part: at rest the model's spring compression is within 2 mm of the recorded one on each of the 20 cars.

## Bump stops and droop stops

- A bump stop is a rubber that, in the car's data, touches at a wheel travel set by the car's geometry and the setup's toe. Where the game's stop really touches was not confirmed, and the forces on the stops do not add up on every car. Its force rises with how far it is pressed in. From 70 % of its length it pushes back no harder; at 85 % the game has a rigid contact.
- `suspension.onBumpStop` is 100 from the first touch. `suspension.bumpStopFull` is 100 from the 70 % point: the "bottoming out" event.
- The 70 % rule was checked once in the game: the marks came where the driver felt the car bottom out. That the force stays the same between 70 % and 85 % is read from the program, not checked.
- A droop stop holds the wheel at the bottom of its travel; on some cars it is a strap. `suspension.onDroopStop` is 100 while a wheel hangs on it.
- The model leaves the stop's own damping out.

## Dampers

- Each damper has a slow rate below its knee speed and a fast rate above it, for bump (compressing) and for rebound (extending). The knee speeds are the car's own: 0.2 m/s where the data has none.
- Up to the knee speed the force is the slow rate × the damper's speed; past it, the slow rate × the knee speed + the fast rate × the speed beyond the knee.
- On the Fiat 131 Abarth, the Lancia Delta Integrale and the Subaru Impreza the knee speeds are a setting (Bump Transition, Rebound Transition); `suspension.fastDamping` uses the setting's value there, and the car data's on the others.
- `suspension.compressionSpeed` is the recorded spring compression's change over 0.012 s. `suspension.fastDamping` is 100 while it is at or past the knee speed, only on an axle whose damper moves with its spring in the model. The damper's own speed is not given (topic `not-known`).
- Read from the program; never checked in the running game.

## Anti-roll bars

- The bar's force is K × the difference of the two hubs' heights in the body's frame, at the wheel, with no lever ratio.
- So with the same difference in height, a larger K carries more force from one wheel of the axle to the other.
- Its force was checked on one car standing with its body rolled; how it works in motion was not checked.

## Toe and camber

- Toe is a length change of the steering rod. A positive Toe is toe-in on both axles. On the Lancia Stratos +0.001 m is 0.49° of toe-in per front wheel and 0.23° per rear wheel. Checked once in the game.
- Static camber is the camber at the design position; the geometry's camber change with travel adds to it. Never checked in the running game.

## The tyre as a spring

- Vertically the tyre is a spring with damping: stiffness = the tyre's deflated stiffness + a gain per psi × the pressure. A higher pressure gives a stiffer tyre in this model.
- The game turns each wheel on the tyre's unloaded radius, so nothing in the recording shows how far a tyre is squashed.

## Tyre forces and grip

- The game sends each tyre's force along and across the wheel, its slip ratio, slip angle and aligning torque. These are recorded values, not the model's.
- The car's data holds each tyre's grip data from the game's files: grip at zero load along and across, how grip falls with load, a limit slip angle and a limit slip ratio, the curve's exponents, and an efficiency per surface entry.
- These are the game's names and numbers, not its formula. How the game combines them into a force is not known. The limit slip angle moves within a range by a rule that is not known. See topic `grip`.

## Weight and load

- The running car weighs its data mass, its fuel and a measured extra (crew and the rest), with a measured share on the front springs for 19 of the 20 cars.
- Moment to moment, the recorded tyre loads do not follow the car's acceleration. So the load moved across an axle is not given, and `weight.frontShare`, `weight.leftShare` and `weight.leftMinusRight` give the recorded loads over 0.5 s.
- `tyre.forceOverLoad` is the tyre's force over its load. It is not the grip the car moves by.
