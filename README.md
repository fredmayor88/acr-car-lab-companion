# ACR Setup Studio Companion

A small Windows program for [ACR Setup Studio](https://acr-setup-studio.fredmayor.me). It lets the Setups tab save a setup directly into Assetto Corsa Rally, and replay your recent driving on the car's suspension in 3D. You do not need to open or copy files by hand.

## What it does

- It runs next to the clock as an icon. If you do not see it, click the small arrow (^) next to the clock. It has no window.
- It listens only on this PC (127.0.0.1, ports 48620, 48621 and 48622).
- It answers only the page https://acr-setup-studio.fredmayor.me. Your browser tells the program which site a request comes from, and a site cannot change that. The program refuses requests from every other site. The only exception is `/openapi.json`, a description of the app's local addresses for developers. It holds none of your data.
- It reads and replaces one file of the game: `%LOCALAPPDATA%\acr\Saved\SaveGames\CarSetupsDataSaveSlot.sav`. This is the game's file with your setups.
- It does not write this file while the game (`acr.exe`) is open.
- It keeps a backup of this file before every write.
- It keeps the runs you save in the runs folder: `Documents\ACR Setup Studio\Runs` unless you choose another folder. It makes this folder when it starts. It reads and writes only files there whose name ends in `.acrdrive`. It never replaces or deletes a file there: when a name is taken, it adds ` (2)`, ` (3)` and so on. During a save it puts a temporary file `.run-*.tmp` in the folder, then renames it.
- While the game is open, it reads the game's live driving data and keeps the newest minutes of it in memory, so the page can replay a run. See "What the app reads while the game is open" below.
- It never connects to the internet.
- This protects the save file and the runs folder from other websites, not from programs on your PC. A program on your PC could pretend to be the page. But such a program can already change these files directly, so the companion gives it nothing new.
- It serves one Windows user at a time. If two users are signed in together, the program of the user who started it first answers on the port. The second user's page would then read and write the first user's save file, and it could also save runs into the first user's runs folder and read them.

## What it does not do

- It does not load a setup into a running game. Close the game, save, then start the game.
- When you save from the page, it does not read the setups inside the file. The page prepares the file. The program only checks that the new file is a setups save and is not larger than 16 MB (a real one is well under 1 MB). Then it replaces the old file. With MCP on, it reads your setups when an AI program asks about them. When the AI program saves a setup, the program builds the new file itself, with the page's own code, and writes it with the same checks and the same backup.
- It does not update itself or send any data.
- It does not start with Windows unless you check **Start with Windows** in its menu. Then it adds one value under your user's `Run` key in the registry (`HKEY_CURRENT_USER\Software\Microsoft\Windows\CurrentVersion\Run`). When you uncheck **Start with Windows**, it removes that value. Both ways it also removes the mark Windows keeps for the program when you turn it off in the Startup apps list.
- It does not touch any other file of the game. During a write, it puts a temporary file `.companion-*.tmp` next to the save, then renames it over the save. During the write it also holds a lock file `.companion-save.lock` there, so that the tray app and an AI program never write at the same moment. Windows deletes it when the write ends.
- It does not delete old backups.

## What the app reads while the game is open

While the game is open, the program reads the game's live driving data (speed, steering, pedals, tyres and so on) and the stage clock. The game updates it about 333 times a second. The program keeps the newest 25 minutes of driving, in memory only: older driving is dropped as new driving comes in. Only driving counts: time in the menus, in a pause or with the game closed drops nothing. A run from an hour ago is still there, as long as you have not driven more than the kept minutes since. You can set 15 to 60 minutes: right-click the icon next to the clock and choose **Driving kept**. When you close the program, the data is gone. The program writes a run to disk only when you press **Save…** in the page, into the runs folder: `Documents\ACR Setup Studio\Runs` unless you choose another folder (see "Tray menu" below).

The companion does not send the data anywhere. If Windows keeps your Documents folder in OneDrive, OneDrive uploads the saved runs like your other documents. What an AI program can read is in "Use it with an AI program" below. The program only answers the page https://acr-setup-studio.fredmayor.me, on this PC, with the same checks as for the save file. The page works out what the data means. With MCP on, the program does it too, only for saved runs. The program does not read your player name.

While the game is open, this costs about 1% of one processor core, and a little more for a moment while the page loads a long run. When the game is closed, it does nothing.

## Use it with an AI program

An AI program on your PC, for example Claude Desktop or the ChatGPT desktop app, can answer questions about the runs you saved: where you brake for a corner, what the suspension does in it, whether you shift too early or too late, where you lose time against another run. It uses MCP, a standard way for AI programs to use tools.

1. Right-click the icon next to the clock and check **Enable MCP**. It is off until you check it.
2. Click **How to connect the MCP** and follow the steps. They hold the lines to copy.

For Claude Desktop:

- The short way: download `acr-setup-studio-companion.mcpb` from the page of the latest release:
  https://github.com/fredmayor88/acr-setup-studio-companion/releases/latest
- In Claude: Settings > Desktop app > Extensions > Manage > Advanced settings > Install Extension…, then choose the file.
- The file holds its own copy of the companion. When you install a new version of the companion, install the new file too.
- The other way: Settings > Desktop app > Extensions > Edit config. In some versions: Settings > Developer > Edit config. **How to connect the MCP** holds the lines to put in that file.
- Use only one of the two ways.

How it works:

- The AI program starts the companion's exe itself, with `--mcp`. This also works when the companion is not open. It opens no port and no window.
- It reads the runs in your runs folder, and your own setups in the game's save file when you ask about a setup. It writes in one case only: when the AI program saves a setup. It then adds the setup to the game's save file, or replaces one of the same name when the call says so. It does this only with the game closed, and keeps a backup first.
- It does not read a run larger than 200 MB (about 20 minutes of driving).
- The numbers come from the same calculations as the web page. They are made on your PC.
- The first question about a run takes longer, because the run is calculated first. Later questions are fast.
- It says "not known" when a value cannot be worked out reliably. The game does not record the state of the road or which tyres were fitted, so the AI program asks you.
- The companion sends nothing over the internet. But the AI program sends what it reads to the company behind it, as it does with everything else you give it.
- It gives every value the game allows for each setting of a car, and checks a whole setup against them.
- It gives measurements and explains how the car works. What to change on the setup is the AI program's own opinion, and it can be wrong.

## Get it and start it

1. Open https://github.com/fredmayor88/acr-setup-studio-companion/releases/latest.
2. Download `acr-setup-studio-companion.exe`.
3. Start the exe. The program is not code-signed, so Windows shows "Windows protected your PC" the first time. Click **More info**, then **Run anyway**.
4. An icon appears next to the clock. If you do not see it, click the small arrow (^) next to the clock. The program is running. When it has started, it plays a short sound.

### Optional: check the download

The release also has the file `acr-setup-studio-companion.exe.sha256`. To check that your download is the released file, download that file too, then run this in PowerShell in the folder of the exe:

```
Get-FileHash .\acr-setup-studio-companion.exe -Algorithm SHA256
```

The letters and digits must be the same as the hash in `acr-setup-studio-companion.exe.sha256`. Upper case and lower case do not matter.

## Use it

### Save a setup

1. Start the program.
2. Open the Setups tab of a car on https://acr-setup-studio.fredmayor.me.
3. Press **Connect**. The page now reads your setups from the game.
4. Make your setup and press **Save setup…**. Give it a name, choose the stage and the surface, and press **Save**.
5. The game must be closed when you save. If it is running, the page refuses and tells you.
6. Start the game. The new setup is in the list.

A name the game already has for this car replaces that setup, after you press **Replace**. The pencil and the trashcan beside each of your setups rename and delete it. The game must be closed for these too, and the program keeps a backup first.

### Replay a run

1. Start the program before you drive. It records only while it is open.
2. Drive in the game. The game can stay open for the next steps.
3. Open the Setups tab of the car you drove and press **Connect**.
4. Press **Replay a run** under the 3D view. The page lists your runs, newest first. Click one.
5. In the list on the left, select the setup you drove. The page draws the run with the setup selected there.
6. To keep a run, press **Save…**. The program saves it in the runs folder. The program forgets the driving when you close it.

If Windows blocks the program from writing in Documents (Controlled folder access), allow the program there or choose another runs folder.

## Browsers

- Chrome 158 on Windows 11: works. The first time you press **Connect**, Chrome asks if the site may "access other apps and services on this device". Press **Allow**. After that, the page connects by itself on later visits.
- Firefox on Windows 11: works.
- Edge: not tested.

In a browser that cannot reach the program, the page can still list the setups of a save file you open, but it cannot save.

## Backups

Before every write, the program copies the current file to:

```
%LOCALAPPDATA%\ACR Setup Studio Companion\Backups
```

The file name is `CarSetupsDataSaveSlot_YYYY-MM-DD_HH-MM-SS.sav`. If that name exists, the program adds `-2`, `-3` and so on before `.sav`.

To put a backup back:

1. Close the game.
2. Copy the backup file to `%LOCALAPPDATA%\acr\Saved\SaveGames`.
3. Rename the copy to `CarSetupsDataSaveSlot.sav`. Windows asks whether to replace the existing file. Confirm it.

## Tray menu

Click the icon to see:

- **ACR Setup Studio Companion** and the version number (not clickable)
- **Game: running**, **Game: closed** or **Game: unknown** (not clickable)
- **Driving kept: 25 minutes…**: opens a small window where you set how many minutes of driving the program keeps, from 15 to 60
- **Start with Windows**: when checked, the program starts when you sign in to Windows. If you move the exe or replace it with a newer one under another name, check **Start with Windows** again. If you turn the program off in the Startup apps list of Windows, the line shows unchecked.
- **Enable MCP**: a checkbox, saved in the settings file (`mcp`); unchecked by default. When it is checked, an AI program can ask about your saved runs, and save a setup into the game (see "Use it with an AI program" above).
- **How to connect the MCP**: writes short instructions to `How to connect the MCP.txt` in the program's folder (next to the settings file) and opens it in your text editor, so you can copy the lines. It is rewritten each time, in the language of the menu.
- **Language**: opens the list of languages (see "Languages" below)
- **Open ACR Setup Studio**: opens the site in your browser
- **Open the backups folder**: opens the folder above
- **Select runs folder…**: opens the Windows folder picker, where you choose another folder for saved runs. The runs saved before stay in the old folder.
- **Open the runs folder**: opens the runs folder
- **Copy recent log lines**: copies the last lines of the log, to paste into a problem report
- **Show the log file in Explorer**: opens the folder of the log, with the log file selected
- **Quit**: stops the program

## Languages

The app is in English, Spanish, Japanese, French, German, Italian and Simplified Chinese. It starts in the language of Windows, or in English when Windows uses another language. To choose one yourself, right-click the icon and open **Language**; **System default** goes back to the language of Windows. The log file is in English, except for error texts that come from Windows.

## If something goes wrong

The app keeps a log in `%LOCALAPPDATA%\ACR Setup Studio Companion\companion.log`. It records when the app started, each request from the page, how the app answered, and errors. It never records what is in your setups. It records the names of the run files you save and open. It never records the runs folder you chose. Paths inside your user folder are written as `%LOCALAPPDATA%`, `%USERPROFILE%` or `%DOCUMENTS%`, so the log does not carry your Windows user name. The settings (the minutes of driving kept, the runs folder, the language and whether MCP is enabled) are kept in `%LOCALAPPDATA%\ACR Setup Studio Companion\settings.json`.

To report a problem: right-click the icon next to the clock, choose **Copy recent log lines**, and paste them into a new issue at https://github.com/fredmayor88/acr-setup-studio-companion/issues. To look at the file yourself, choose **Show the log file in Explorer** in the same menu. When an AI program starts the MCP server, the server writes its own log, `mcp.log`, in the same folder; **Copy recent log lines** copies only `companion.log`, so for a problem with an AI program, attach `mcp.log` to the issue.

## For programmers: build it yourself

You do not need this to use the program: just download the exe (see "Get it and start it").

To build it yourself, you need Windows, Go 1.27.4 or newer, and git.

The program includes some files of the website, which is in the folder `site` as a git submodule. Clone with the submodule:

```
git clone --recurse-submodules https://github.com/fredmayor88/acr-setup-studio-companion.git
```

In a copy cloned without it, run `git submodule update --init` once. After a `git pull` that moves the submodule, run it again.

```
go build -ldflags "-H=windowsgui -s -w" -o acr-setup-studio-companion.exe .
go test ./...
```

Add `-X main.version=0.1.0` inside the `-ldflags` text to set the version shown in the menu.

The option `--dev` also lets pages served from `http://localhost` or `http://127.0.0.1` use the program. Use it only to develop the page.

The option `--help` shows the supported options. An option the program does not recognize stops it with a message. With `--mcp`, the other options are ignored.

The texts are in `internal/lang/texts.go`, one table per language. The languages are those of the website, in the same order: a language added there is added here too, in `All` in `internal/lang/lang.go`.

## Licence

AGPL-3.0. See the `LICENSE` file.

The licences of the libraries it contains are in `THIRD-PARTY-LICENSES.txt`.
