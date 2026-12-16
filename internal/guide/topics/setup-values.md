# The setup values

`setup` gives a setup's values with their range and default, and what the model calculates from them: ride height, rake, wheel rate, ride frequency, camber, toe, free travel to each stop, axle weight at rest, gearing, roll centre, front and rear roll stiffness and damping ratio, and how these change along the travel. It takes the run's setup, a default setup, or one of the player's own from the game's save file, optionally with some values changed, or against a second setup. It gives the model's values at rest, not a new run: how the car would behave on the road with other values is not known to the tools.

A setting's id is `Section.Axle.Name`, such as `Suspensions.Front.SpringStiffness`; Axle is Front, Rear or, for a centre differential, Centre. Not every car has every setting. A surface can narrow a setting's range: Spring Stiffness on gravel on six cars.

## Springs

- Spring Stiffness (`Suspensions.<Axle>.SpringStiffness`, N/m): the spring's rate K in the spring force (topic `physics-model`). The rate at the wheel is K times the motion ratio squared. K changes the wheel rate, the ride frequency, and where the car rests in its travel under its weight.
- Adjuster Ring (`Suspensions.<Axle>.AdjusterRing`, m): a spring seat. It adds to the spring's compression, so it changes where the car rests in its travel and its ride height. It moves neither the damper nor the stops: the travel between the stops stays the same.

## Dampers

- Slow Bump, Slow Rebound, Fast Bump, Fast Rebound (`Dampers.<Axle>.*`, N·s/m): the damper's rate below (slow) and above (fast) its knee speed, compressing (bump) and extending (rebound).
- Bump Transition, Rebound Transition (m/s), on the Fiat 131 Abarth, the Lancia Delta Integrale and the Subaru Impreza: the knee speeds. The model does not use these two settings. Other cars have fixed knee speeds of their own.
- The dampers do not change where the car rests, and the setup check cannot see them.

## Anti-roll bars

- Anti-roll Bar Stiffness (`Axles.<Axle>.ARBStiffness`, N/m): K in the bar's force, K × the difference of the axle's two hub heights. 0 is no force from the bar.

## Wheels

- Pressure (`Wheels.<Axle>.TyrePressure`, psi): the tyre's vertical stiffness is its deflated stiffness + a gain per psi × the pressure. The recorded `tyre.pressure` starts at the setup's value. What the game's grip does with the pressure is not known.
- Camber (`Wheels.<Axle>.Camber`, degrees): the static camber at the design position; the geometry adds its camber change along the travel.
- Toe (`Wheels.<Axle>.Toe`, m): a length change of the steering rod. Positive is toe-in on both axles. On the Lancia Stratos +0.001 m is 0.49° of toe-in per front wheel and 0.23° per rear wheel.

## Brakes

- Front Bias (`Brakes.BrakesMain.FrontBias`): the front brake bias, in steps of 0.005 from 0.25 to 0.75. The run records it as `brakes.bias`, the same through the run.
- `brakes.frontShare` is the front tyres' share of the braking force in the run. It is not the bias: engine braking and locked wheels are in it, and braking hard without locking it is up to 37 points over the bias on the recorded runs.
- Discs, calipers, pads, master cylinders, the proportioning valve and the Handbrake Force have no part in the model's forces. The handbrake is not in the data.

## Drivetrain

- Gear Set, Primary Gear and the differential ratios set the gearing: the speed in each gear at given revs.
- An axle with a differential setting is a driven axle.
- The model holds no differential: how the game shares the engine's force between the wheels, and what LSD Preload, LSD Power/Coast Ramp and Plates Number do there, is not known to the tools.

## Not in the model

- Settings the page does not edit (ABS, traction control, lights, force feedback, and on three cars an engine map and a throttle map) are kept in the save file, but nothing in the model uses them.
