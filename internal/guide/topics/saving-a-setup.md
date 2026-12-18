# Saving a setup

`save_setup` is the only tool that writes. Call it only when the player asked for a setup to be saved, and tell the player the name, the stage and the values first. It adds a setup of a car to the game's save file of setups, as the site's Setups page saves one, or with `replace` saves over one of the same name. The game must be closed. The app keeps a backup of the save file before every write.

## Arguments

- `car`: the car's id, such as "lancia-stratos".
- `name`: the name the game lists the setup under: 1 to 15 characters once the spaces at its ends are left out. A longer name is refused, never cut. A name with a line break, a control character, an invisible formatting character (such as a zero-width space) or half of a two-part character (a lone surrogate) is refused.
- `stage`: the stage the setup is saved for, by id. `setup` with `car` alone lists the car's stages (`stages`), each with the surfaces the game lists it with.
- `surface`: one of the surfaces the car's stages are listed with. Every value must be legal on it. A surface the stage itself is not listed with is taken all the same, as the game allows it, and the answer says so.
- `from`: the setup to start from, by name: one of the car's default setups or one of the player's own. `fromOwn` true takes the player's own where a default setup has the same name.
- `changes`: setting ids and new values, taken as `setup` takes them; any number, a whole setup included. Without it: the values of `from` as they are.
- `replace`: true to save over the car's setup of this name.

`car`, `name`, `stage`, `surface` and `from` are required.

## Refusals

An error answer means nothing was saved. The one exception is save-failed. Its code:

- bad-request: the name, the stage, the surface or something in `changes` is not what the tool takes (see above).
- unknown-car, unknown-setup: no car, or no setup in `from`, of that name; with `fromOwn` true, no own setup of that name.
- not-legal: a value is not legal on `surface`; each is named with the values it takes. The tool changes no value by itself, so two more cases refuse the save too:
  - A caliper or pads not sent no longer fit the disc or caliper sent. The answer names the options that fit, and the pads that go with each caliper, to send in `changes` (in a long answer the pads are left to `optionsBy` of `setup`).
  - `from` is one of the player's own and holds a value the Setups page repairs when it reads the setup: a part that does not fit the part it goes on, an option the car does not have, or a setting the setup lacks. Each is named with what it takes; sent in `changes`, it is saved.
- name-taken: the car already has a setup of this name and `replace` is not true. With `replace` true the new setup takes that one's place in the game's list. With several setups of the name it takes the place of the one in `from` when that is one of them, else of the newest; the others stay. With `replace` true and no setup of the name, the setup is added, and the answer says nothing was replaced.
- no-save: the game has no save file of setups, or it cannot be read. One setup must be saved in the game first.
- game-running: the game is running. The app writes only while the game is closed; the tool cannot close it.
- changed: something else wrote the save file during the save, twice. After the first time the tool reads the file again and saves on it.
- call-ended: the call ended before the file was written, or "Enable MCP" was switched off. Call `save_setup` again.
- cannot-save: this version of the app cannot save setups.
- not-a-setups-save: the app did not take the new file as a save file of setups.
- save-failed: the app could not finish the save; whether the setup was saved is not known. `setup` with `car` alone lists the player's own setups as the file holds them now.

## The answer

- `saved`: the car, the name, the stage (id, name, location), the surface, `replaced`, `place` and `backup`. `place` gives n, the setup's place in the car's list in the save file, from 1, in the order the game lists them, and of, how many the car has there. A new setup is last in the list; with `replace` it takes the replaced one's place. `backup` is the file name of the copy of the save file from before the write (null when the app gave none).
- `from`: the setup it started from, a default or one of the player's own.
- `changed`: each setting sent whose value differs from `from`, from and to; from is null for a setting the setup in `from` lacked.
- `wheelsDiffered`: only when `from` is the player's own and has different values on the left and the right wheel of an axle. The setup is saved with one value on both wheels, as the Setups page saves it: each such setting with its `left` and `right` value and the one value `saved`, the left wheel's unless `changes` sets it.
- `notFromTheSetup`: the settings the Setups page does not edit (such as the engine map) are taken as the page takes them: from the setup in `from` when it is one of the player's own and still in the file, else from the player's newest setup of the car, and from the car's default setup for the surface where that setup has none. Each one that differs from `from`, or that `from` has no value for, is named with its `key`, the value `saved`, and `inFrom`, the value in `from` (null where it has none).
- `note`: the same facts in sentences: the game lists the new setup after its next start, and, when they apply, that nothing was replaced, what `wheelsDiffered` and `notFromTheSetup` name, and that the stage is not listed with the surface.
