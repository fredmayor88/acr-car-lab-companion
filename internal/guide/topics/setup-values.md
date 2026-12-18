# The setup values

`setup` gives what the model works out from a setup at rest, as the site's Setups page does; its description lists what. The roll centre, front and rear roll stiffness, damping ratio, and camber and toe along the travel are not known; the answer says why. A value outside the car's data is still worked out and marked `legal: false`; `changes` takes such a number as it is, unless it cannot be a real value. How the car behaves on the road with other values is not known. The model uses the tyres the page picks for the setup's surface (`tyresForSurface`, `modelUses`); `radiusFromTyresFor` names the surface whose tyres set the gearing's rolling radius. None of them is the tyres fitted.

With `car` alone, `setup` lists the car's default setups, the player's own, the tyres and the stages. With a setup: every legal value on its surface, as a range with its step or all options. `optionsBy` gives them for each option of the setting in `dependsOn` (calipers by disc, pads by caliper). `changes` takes one value or a whole setup: `changed.notLegal` names the illegal numbers, a wrong option is refused.

A setting's id is `Section.Axle.Name`, such as `Suspensions.Front.SpringStiffness`; Axle is Front, Rear, Centre (a centre differential), or BrakesMain and GearboxMain (the whole car). Not every car has every setting. A surface can narrow a range: Spring Stiffness on gravel on six cars.

## Springs

- Spring Stiffness (`Suspensions.<Axle>.SpringStiffness`, N/m): the rate K in the spring force (topic `physics-model`). The rate at the wheel is K × the motion ratio squared. K changes the wheel rate, the ride frequency, and where the car rests under its weight.
- Adjuster Ring (`Suspensions.<Axle>.AdjusterRing`, m): a spring seat that adds to the spring's compression: it changes where the car rests in its travel and its ride height. It moves neither the damper nor the stops: the travel between them is the same.

## Dampers

- Slow Bump, Slow Rebound, Fast Bump, Fast Rebound (`Dampers.<Axle>.*`, N·s/m): the damper's rate below (slow) and above (fast) its knee speed, compressing (bump) and extending (rebound).
- The dampers do not change where the car rests; the setup check cannot see them.

## Anti-roll bars

- Anti-roll Bar Stiffness (`Axles.<Axle>.ARBStiffness`, N/m): K in the bar's force, K × the difference of the axle's two hub heights. 0 is no force.

## Wheels

- Pressure (`Wheels.<Axle>.TyrePressure`, psi): the tyre's vertical stiffness is its deflated stiffness + a gain per psi × the pressure. The recorded `tyre.pressure` starts at the setup's value. What the game's grip does with the pressure is not known.
- Camber (`Wheels.<Axle>.Camber`, degrees): the static camber at the design position; the geometry adds its camber change along the travel.
- Toe (`Wheels.<Axle>.Toe`, m): a length change of the steering rod; positive is toe-in on both axles. On the Lancia Stratos +0.001 m is 0.49° of toe-in per front wheel, 0.23° per rear wheel. The rod also moves where the stops touch, by up to 5 mm of wheel travel; the free travel to each stop is worked out along the geometry with the setup's toe.

## Brakes

- Front Bias (`Brakes.BrakesMain.FrontBias`): in steps of 0.005 from 0.25 to 0.75. The run records it as `brakes.bias` in percent (0.53 is 53) at each moment; 50 on a car without the setting. The player can move it during a stage with keys set in the game. The setup check compares the value at the stage's start.
- `brakes.setupBias`: the Front Bias of the setup the run is worked out with, in percent, the same in every record.
- `brakes.frontShare`: the front tyres' share of the braking force in the run. It is not the bias: engine braking and locked wheels are in it, and on the recorded runs it differs even braking hard with no wheel locked.
- Discs, calipers, pads, master cylinders, the proportioning valve and the Handbrake Force have no part in the model. The handbrake is not in the data.

## Drivetrain

- Gear Set, Primary Gear and the differential ratios set the gearing: the speed in each gear at given revs.
- An axle with a differential setting is a driven axle.
- The model holds no differential: how the game shares the engine's force between the wheels, and what LSD Preload, LSD Power/Coast Ramp and Plates Number do there, is not known.

## Two setups

- `setup` with `against` (a setup's name) or `againstRun` (a second run of the same car) gives the settings and the numbers at rest that differ, each with both values. With `againstRun` it is the setup `run_overview` names for that run. Only setups of one car can be compared.
- `same`: no value differs.
- On different tyres, the `tyresNote` inside `against` says the numbers at rest can also differ from the tyres. The `tyresNote` at the top is the note on the tyres the page picks (above).
- A note says when either run's check says its setup is most likely not the one driven.
- A note says when either run moved the brake bias during the stage: the setup's own value is compared; `run_overview` gives `brakeBiasInStage`.
- A second run without a setup, or whose setup its check refused, gives "not known" with the reason. The `setup` argument is the first run's: to compare a known setup with it, name it with `against`.

## Not in the model

- Settings the page does not edit (ABS, traction control, lights, force feedback, and on three cars an engine map and a throttle map) are kept in the save file; the model uses none of them.

## Saving a setup

`save_setup` takes `car`, `name` (1 to 15 characters), `stage`, `surface`, `from` (a default setup or the player's own: `fromOwn` when both have the name) and `changes` as `setup` does. Every value must be legal on `surface` (`setup` gives the legal values): any that is not refuses the save and is named. Also refused: the game running, no save file, a name the car has unless `replace` is true (then the new setup takes its place), the file changing twice while saving. The app keeps a backup first.
