# Hits

## Hits and touches

- `events` lists a hit where a push on the car does not come through the tyres. `kinds` ["hit"] gives the hits alone. What was hit is not known, nor where on the body.
- A touch is a hit with the hits whose starts are less than 1 s after the end of the hit before: a car bouncing along a wall or a bank hits it several times in one touch. Count the touches, not the hits. `events` gives them as `touches`, `run_overview` as `hitTouches`.
- A touch gives the speed change and the side of its hardest hit; speed changes are not added up, as they point different ways. `hardestAt` is the time of the hardest hit when it is not the first.
- In `corners`, a corner's `hits` counts the touches and the landings in it. A touch and a landing whose starts are at most 0.3 s apart count once. A touch across the edge between two corners counts in both, so the corners' `hits` can add up to more than the run's touches.

## How hard

- `speedChangeKmh` is the number to compare: the change of the car's speed that the hit alone gave it, in km/h (its `impulse` over the car's mass, the mass worked out from the run). What the speedometer shows differs, as the tyres work at the same time.
- A car can bounce back off what it hit, so the speed change can be larger than the speed before (`speedBeforeKmh`): 30 km/h before and 40 km/h of change means the car left at 10 km/h the other way.
- `meanForce` is the impulse over the hit's `duration`: it can be compared too. `peakForce` is the largest push in one record. It depends on the time between two records (3 ms) and can be higher in truth: it is approximate.

## From which side

- `pushedFrom` gives the side the push came from: `angle` in degrees seen from above (0 from the front, 90 from the left, 180 from the rear, -90 from the right), `up` how many degrees the push points up (negative: down), and `word`: front, left front, left, left rear, rear, right rear, right or right front, 45 degrees each.
- `word` is "below" when the push points 45 degrees up or more, and "above" when it points 45 degrees down or more. "below" says where the push came from, not what was hit.
- The push holds the friction too. So a wall straight at the car's left side reads as left front, and one at the right side as right front; a front corner at speed can read as front.
- `severalPushes`: the push turned during the hit and came from more than one side, so no side is given. Its `impulse` and speed change are the size of the sum of its pushes. A touch whose hardest hit has `severalPushes` has no side; `events` lists each hit of the touch with its own.

## Runs without the tyres' forces

- Older runs do not hold the tyres' forces: `run_overview` gives `forcesRecorded` false for them. In such a run, and in a run recorded with its records too far apart, a hit is found from the push up on the car alone. Its strength is the largest push up on the body in N, and a touch gives `largestPushUp`. Its side, its speed change and its force are not known; the answer's note says why.
