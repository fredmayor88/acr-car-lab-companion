# The setup values

`setup` gives what the model works out from a setup at rest, as the site's Setups page shows it; its description lists what. The roll centre, the front and rear roll stiffness, the damping ratio, and camber and toe along the travel are not known: the answer gives the reasons. A value outside what the car's data takes is worked out all the same and marked `legal: false`; `changes` takes such a number as it is, unless it cannot be a real value. How the car would behave on the road with other values is not known to the tools. The model works with the tyres the page picks for the setup's surface (`tyresForSurface`, `modelUses`), and `radiusFromTyresFor` names the surface whose tyres set the gearing's rolling radius: none of them is the tyres fitted.

With `car` alone, `setup` lists the car's default setups, the player's own, the tyres and the stages. Saving a setup: topic `saving-a-setup`. With a setup: every legal value on its surface, as a range with its step or all options. `optionsBy` gives them for each option of the setting in `dependsOn` (calipers by disc, pads by caliper). `changes` takes one value or a whole setup: `changed.notLegal` names the illegal numbers, a wrong option is refused.

A setting's id is `Section.Axle.Name`, such as `Suspensions.Front.SpringStiffness`; Axle is Front, Rear, Centre for a centre differential, or BrakesMain and GearboxMain for a setting of the whole car. Not every car has every setting. A surface can narrow a setting's range: Spring Stiffness on gravel on six cars.

## Springs

- Spring Stiffness (`Suspensions.<Axle>.SpringStiffness`, N/m): the spring's rate K in the spring force (topic `physics-model`). The rate at the wheel is K times the motion ratio squared. K changes the wheel rate, the ride frequency, and where the car rests in its travel under its weight.
- Adjuster Ring (`Suspensions.<Axle>.AdjusterRing`, m): a spring seat. It adds to the spring's compression, so it changes where the car rests in its travel and its ride height. It moves neither the damper nor the stops: the travel between the stops stays the same.

## Dampers

- Slow Bump, Slow Rebound, Fast Bump, Fast Rebound (`Dampers.<Axle>.*`, N·s/m): the damper's rate below (slow) and above (fast) its knee speed, compressing (bump) and extending (rebound).
- The dampers do not change where the car rests, and the setup check cannot see them.

## Anti-roll bars

- Anti-roll Bar Stiffness (`Axles.<Axle>.ARBStiffness`, N/m): K in the bar's force, K × the difference of the axle's two hub heights. 0 is no force from the bar.

## Wheels

- Pressure (`Wheels.<Axle>.TyrePressure`, psi): the tyre's vertical stiffness is its deflated stiffness + a gain per psi × the pressure. The recorded `tyre.pressure` starts at the setup's value. What the game's grip does with the pressure is not known.
- Camber (`Wheels.<Axle>.Camber`, degrees): the static camber at the design position; the geometry adds its camber change along the travel.
- Toe (`Wheels.<Axle>.Toe`, m): a length change of the steering rod. Positive is toe-in on both axles. On the Lancia Stratos +0.001 m is 0.49° of toe-in per front wheel and 0.23° per rear wheel. The rod also moves where the stops touch, by up to 5 mm of wheel travel, and the free travel to each stop is worked out along the geometry with the setup's toe.

## Brakes

- Front Bias (`Brakes.BrakesMain.FrontBias`): the front brake bias, in steps of 0.005 from 0.25 to 0.75. The run records it as `brakes.bias` in percent (0.53 is 53) at each moment; on a car without the setting it is 50. The player can move the bias during a stage with keys assigned in the game. The setup check compares the value at the stage's start.
- `brakes.setupBias` is the Front Bias of the setup the run is worked out with, in percent, the same in every record.
- `brakes.frontShare` is the front tyres' share of the braking force in the run. It is not the bias: engine braking and locked wheels are in it, and braking hard with no wheel locked, it differs from the bias on the recorded runs.
- Discs, calipers, pads, master cylinders, the proportioning valve and the Handbrake Force have no part in the model's forces. The handbrake is not in the data.

## Drivetrain

- Gear Set, Primary Gear and the differential ratios set the gearing: the speed in each gear at given revs.
- An axle with a differential setting is a driven axle.
- The model holds no differential: how the game shares the engine's force between the wheels, and what LSD Preload, LSD Power/Coast Ramp and Plates Number do there, is not known to the tools.

## Two setups

- `setup` with `against` (a setup's name) or `againstRun` (a second run of the same car) gives the values that differ, each with this setup's value and the other's, and the numbers at rest that differ. With `againstRun` the second setup is the one `run_overview` names for that run. Only setups of one car can be set against each other.
- `same`: no value differs.
- On different tyres, the `tyresNote` inside `against` says the numbers at rest that differ can come from the tyres as well as the settings. The `tyresNote` at the top of the answer is another: the tyres are those the page picks for the setup's surface, as the game does not record which were fitted.
- A note says when the check of either run says its setup is most likely not the one driven: then the answer may not compare the setups driven.
- A note says when the brake bias was moved during the stage in either run: the value compared is the setup's own; `run_overview` of that run gives `brakeBiasInStage`.
- A second run without a setup, or whose setup its check refused, gives "not known" with the reason. The `setup` argument is the first run's: to set a known setup against it, name it with `against`.

## Not in the model

- Settings the page does not edit (ABS, traction control, lights, force feedback, and on three cars an engine map and a throttle map) are kept in the save file; nothing in the model uses them.
