# Grip and its limits

## Ask first

- `unused_grip`, and every grip value, takes two required arguments: `road` (dry, wet, snow or unknown) and `tyre` (one of the car's tyre ids, or unknown). Ask the player for both. Never guess them: the game records neither the road's surface nor the tyres.
- The limit slip angle is about 10 degrees for tarmac tyres, 12.5 for wet tyres and 31 for gravel tyres, so a wrong tyre gives a wrong answer.
- Anything but `dry` answers "not known for this road yet". `unknown` tyres answer "not known".
- Where the wheels' size in the run does not fit the named tyre, the answer says so and gives nothing. Tyres of the same size cannot be told apart this way.

## The slide share

- Each tyre's data gives a limit slip angle and a limit slip ratio. A tyre's slide share is hypot(tan(slip angle) / tan(limit angle), slip ratio / limit ratio), from the game's own slip angle and slip ratio. 1 is the limit.
- An axle's slide share is the mean of its two tyres' shares, weighted by their loads, over 0.1 s. A wheel in the air has none.
- It needs no maximum grip, so it works also in a run that was cautious from start to end.
- That a tyre is at its limit near these slips is taken from the names in the game's data and from recorded runs, not from the game's program. The game moves the limit slip angle within a range by a rule that is not known; the slide share uses the data's base value. A smaller limit on a wet or snowy road would show unused grip that is not there: that is why only dry roads answer.

## Unused grip

- A place with unused grip: at least 0.5 s above 30 km/h, the throttle under 95 %, and both axles' slide share under 0.30, up to the stage's finish. Places are ordered by (1 - the larger slide share) × time.
- Tested on four runs on tarmac and gravel: of the time it marks, 98 to 100 % was really under 70 % of the grip. It finds only part of that time: 39 to 86 % of it on three runs. So what it shows is right, and it misses some.
- One rule for every car; it was not tested car by car.
- Call it "unused grip". It is not lost time.
- A crest, a narrow road, the next corner or waiting for the car to turn are also reasons for unused grip. Look at the pedals, the steering, the road (`road.crest`) and the corner at each place before you name a cause.

## Grip used in percent

- Given only where the run shows an axle's maximum. An axle reached its limit when its tyres spent at least 2 s (both tyres' time added, halved) at a slide share of 0.8 to 1.5, each with over 1200 N on it, above 30 km/h.
- The maximum is a straight line of force over load against load, fitted through those moments: one line per axle, braking and cornering together. Grip used is the axle's tyre forces over (that line × load), both over 0.1 s.
- Where the run never reached an axle's limit, there is no percentage: the answer says so and gives the slide share and the force over load.
- Each answer says how much the maximum varied in the run. On tarmac a grip curve from a run's first half explained 91 to 96 % of its second half; on gravel 46 to 81 %, because the surface changes.
- The tools do not predict the maximum grip from gentle driving: tested, that came out up to 35 % too high on gravel.

## Force over load

- `tyre.forceOverLoad` is the size of a tyre's force along and across over its load, with no value under 1200 N. The four loads do not follow the car's vertical acceleration record by record, so it is not the grip the car moves by.
