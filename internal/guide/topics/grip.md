# Grip and its limits

## Ask first

- `unused_grip` and the grip values (`tyre.slideShare`, `axle.slideShare`, `axle.gripUsed`) need `road` and `tyre`. Ask the player for both: the game records neither the road's surface nor the tyres. Dry tarmac and dry gravel are both `dry`.
- Only `dry` is known so far: on a wet or snowy road the game moves the tyres' limit slip angle by a rule that is not known. `unknown` tyres give "not known".
- The limit slip angle is about 10 degrees for tarmac tyres, 12.5 for wet tyres and 31 for gravel tyres, so a wrong tyre gives a wrong answer.

## The tyres check

- Where the wheels' size in the run does not fit the named tyres, the answer says so and gives nothing. Tyres of the same size cannot be told apart this way.
- The run's forces are checked against the named tyres: at the places, both axles' force over their load must stay under 70 % of the run's own highest for 95 % of the time or more (`forcesUnderPct`). With under 2 s of places the check is not made, and the note says so.
- It does not notice a tarmac tyre named for a gravel run, another tarmac tyre for a tarmac run, or (on 1 of 7 tarmac runs tested) a gravel tyre of the same size.
- When the forces do not fit, the answer is "not known" and the refusal names a value, such as "GravelSoft 78 %" (also in `tyreConfirmedValue`). Ask the player again which tyres were fitted. Only when the player is sure, ask again with that value as `tyreConfirmed`. The answer then rests only on the player's word, and its note says so.
- When an axle reached the named tyres' limit for 2 s or more and the forces still do not fit, the run contradicts itself with these tyres: other tyres were most likely fitted. No value answers this refusal: ask the player which tyres were fitted.

## The slide share

- Each tyre's data gives a limit slip angle and a limit slip ratio. A tyre's slide share is hypot(tan(slip angle) / tan(limit angle), slip ratio / limit ratio), from the game's own slip angle and slip ratio. 1 is the limit.
- An axle's slide share is the mean of its two tyres' shares, weighted by their loads, over 0.1 s. A wheel in the air has none.
- It needs no maximum grip, so it works also in a run that was cautious from start to end.
- That a tyre is at its limit near these slips is taken from the names in the game's data and from recorded runs, not from the game's program. The game moves the limit slip angle within a range by a rule that is not known; the slide share uses the data's base value. A smaller limit on a wet or snowy road would show unused grip that is not there: that is why only dry roads answer.

## Unused grip

- A place: 0.5 s or more above 30 km/h, the throttle under 95 %, both axles' slide share under 0.30 and each axle on the road, up to the stage's finish. Each list puts first the places with the most (1 - the larger slide share) × time.
- A place outside every corner where the path is straight all through it (a radius over 1000 m) is in `onStraights`; every other place is in `inCorners`. One there with `corner` null lies in no listed corner: a gentle bend, or a straight with a slight curve or a corner's edge in it.
- On a straight with the brake off, the tyres stay far from their limit even at full throttle, so what is left there is throttle, not grip. `sidewaysG` is the place's median sideways acceleration: where it is small, the tyres do little sideways work, and what is left is mostly throttle, as on a straight.
- With `pedals` "brake", the grip left is unused braking grip.
- A crest, a jump or rough ground, a narrow road, the next corner or waiting for the car to turn are also reasons for unused grip. Look at the pedals, the steering, the road (`road.crest`) and the corner at each place before you name a cause.
- The rule was tested on 19 dry tarmac and 2 gravel recordings, whose tyres were assumed, not recorded. On four runs on tarmac and gravel nearly all the time it marked was really under 70 % of the grip, and it missed some.
- One rule for every car; it was not tested car by car.
- Call it "unused grip". It is not lost time.

## Grip used in percent

- Given per axle only where the run shows that axle's most: its tyres spent at least 2 s (both tyres' time added and halved) at a slide share of 0.8 to 1.5, each with over 1200 N on it, above 30 km/h (`limit`).
- The most is a least-squares line of force over load through those moments: one line per axle, braking and cornering together. Grip used is the axle's tyre forces in percent of that line at the load, both over 0.1 s, in steps of 5 and at most 100; in `unused_grip` over 100 reads "at the limit".
- The answer says how much that line varied in the run. `halvesApartPct` is how far apart the most was in the stage's first and second half, at the middle load at the limit. `spreadPct` is the width of force over load around the line, over the middle 80 % of the moments at the limit.
- No grip used for an axle whose halves are over 10 % apart, that has a half with under 0.5 s at the limit, or whose spread is 30 % or more. `noGripUsed` says why, and its places give `forceOverLoad` instead.
- The tools do not predict the maximum grip from gentle driving: tested, that came out up to 35 % too high on gravel.

## Force over load

- `tyre.forceOverLoad` is the size of a tyre's force along and across over its load, with no value under 1200 N. The four loads do not follow the car's vertical acceleration record by record, so it is not the grip the car moves by.
