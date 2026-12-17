# Grip and its limits

## Ask first

- `unused_grip` and the grip values (`tyre.slideShare`, `axle.slideShare`, `axle.gripUsed` in `measure`, `series` and `compare_runs`) need `road` and `tyre`. Ask the player for both. Dry tarmac and dry gravel are both `dry`. `unknown` gives "not known".
- `run_overview` lists the car's tyre ids with their names in the game (`namesInGame`).
- What answers on which road:
  - `dry`: only the dry tarmac and gravel tyres were tested (TarmacSoft, TarmacMedium, TarmacHard, GravelSoft, GravelMedium, GravelHard). Any other tyre on a dry road gives "not known".
  - `wet`: only `unused_grip` with TarmacWet. `snow`: only `unused_grip` with FullSnow. Other tyres there give "not known".
  - The slide share and grip used in percent are known on a dry road only. On a wet or snowy road the tyres' limit slip is not known; `tyre.forceOverLoad` answers there.
- `compare_runs` takes one road and one tyre for both runs. Ask whether both runs had the same. If not, leave the grip values out of `compare_runs` and ask `measure` or `series` of each run.

## The tyres check

- First the wheels' size: where the run's wheels do not fit the named tyres' size, the answer is "not known". Tyres of the same size cannot be told apart this way.
- Then the forces (`tyreCheck`). At slip angles of 1 to 2 degrees a tyre's force grows in a straight line with the angle, and how steeply depends on the tyre. `ratio` gives, per axle, how fast the force grew against what the named tyres give: 0.5 to 1.2 fits. `forces` is "fits", or "not-checked" when no axle had 1 s at such angles; the answer is then given and says so.
- `alsoFit` names the car's other tyres that the size and the forces fit too. The check cannot tell them apart: which of them was fitted rests on the player's word.
- When the forces do not fit, grip used and unused grip are "not known", and the refusal names the tyres that would fit. Ask the player again which tyres were fitted, and call again with the tyres the player names. Nothing overrides the check.
- On 35 recorded runs it refused the right tyres on none. It tells gravel, winter and snow tyres from dry tarmac tyres; it does not tell wet tyres from dry tarmac tyres.

## The slide share

- Each tyre's data gives a limit slip angle and a limit slip ratio: about 10 degrees for tarmac tyres, 12.5 for wet tyres and 31 for gravel tyres. A tyre's slide share is hypot(tan(slip angle) / tan(limit angle), slip ratio / limit ratio), from the game's own slip angle and slip ratio. 1 is the limit.
- An axle's slide share is the mean of its two tyres' shares, weighted by their loads, over 0.1 s. A wheel in the air has none.
- It needs no maximum grip, so it works in a cautious run too.
- That a tyre is at its limit near these slips comes from the game's data and recorded runs. On a wet or snowy road the limit slip is not known.

## Unused grip on a dry road

- `rule` is "slide-share". A place: 0.5 s or more above 30 km/h, the throttle under 95 %, both axles' slide share under 0.30 (0.25 with gravel tyres: they give their most force at about 0.8 of their limit slip) and each axle on the road, up to the stage's finish.
- A place outside every corner where the path is straight all through it (a radius over 1000 m) is in `onStraights`; every other place is in `inCorners`. One there with `corner` null lies in no listed corner, such as a gentle bend.
- On a straight with the brake off, the tyres stay far from their limit even at full throttle, so what is left there is throttle, not grip. `sidewaysG` is the place's median sideways acceleration: where it is small, what is left is mostly throttle, as on a straight.
- With `pedals` "brake", the grip left is unused braking grip.
- Tested on 20 dry tarmac and 4 gravel recordings. One rule for every car.

## Unused grip on a wet road or snow

- `rule` is "share-of-highest-force". A place is as on a dry road, but both axles' force over load is under 60 % of that axle's highest in this run (`highestForce`). Each place gives `forceOfHighestPct` in place of the slide share.
- It answers only when an axle was at its limit for 3 s or more (`limitSeconds`, `reachedLimit`). Otherwise the highest stays under what the tyres could give, and the answer is "not known".
- What it cannot tell: in a careful run places can be missing (an axle under 3 s at its limit is named; in tests a sixth to a third of the time); how much of the grip was used, in percent; whether the road had as much grip at that very place.
- Tested on one car and one stage: 2 wet runs and 3 snow runs.

## Every road

- A crest, a jump or rough ground, a narrow road, the next corner or waiting for the car to turn are also reasons for unused grip. Look at the pedals, the steering, the road (`road.crest`) and the corner at each place before you name a cause.
- Call it "unused grip". It is not lost time.

## Grip used in percent

- Dry road only. Given per axle only where the run shows that axle's most: 2 s or more at its limit (`limit` says how that time is counted).
- The most is a least-squares line of force over load through those moments, one line per axle. Grip used is the axle's tyre forces in percent of that line at the load, over 0.1 s, in steps of 5 and at most 100; in `unused_grip` over 100 reads "at the limit".
- `halvesApartPct` is how far the line differs between the stage's two halves, `spreadPct` the spread around it. No grip used for an axle whose halves are over 10 % apart, that has a half with under 0.5 s at the limit or whose loads do not vary, or whose spread is 30 % or more. `noGripUsed` says why, and its places give `forceOverLoad` instead.
- The tools do not predict the maximum grip from gentle driving: tested, that came out up to 35 % too high on gravel.

## Force over load

- `tyre.forceOverLoad` is the size of a tyre's force along and across over its load, with no value under 1200 N. It is not the grip the car moves by (topic `physics-model`).
