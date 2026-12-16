package lang

// English are the texts in English, the source of the others; the log uses them too.
var English = Texts{
	GameUnknown:   "Game: unknown",
	GameRunning:   "Game: running",
	GameClosed:    "Game: closed",
	DrivingKept:   "Driving kept: %d minutes…",
	StartWithWin:  "Start with Windows",
	EnableMCP:     "Enable MCP (experimental)",
	Language:      "Language",
	SystemDefault: "System default",
	OpenSite:      "Open ACR Setup Studio",
	OpenBackups:   "Open the backups folder",
	SelectRuns:    "Select runs folder…",
	OpenRuns:      "Open the runs folder",
	CopyLog:       "Copy recent log lines",
	ShowLog:       "Show the log file in Explorer",
	Quit:          "Quit",

	KeepLabel: "Minutes of driving to keep (15 to 60):",
	KeepNote1: "Only driving counts. Time in the menus, or with the game closed, drops nothing.",
	KeepNote2: "A shorter time drops the oldest driving at once.",
	OK:        "OK",
	Cancel:    "Cancel",

	ChooseRuns: "Choose the runs folder",

	AlreadyRunning: "%s is already running. Its icon is next to the clock. If you do not see it, click the small arrow (^) next to the clock.",
	LogCopied:      "The recent log lines are copied. Paste them into your message.",
	Help: "Usage: acr-setup-studio-companion.exe [options]\n" +
		"\n" +
		"Options:\n" +
		"  --dev     Also answer pages served from localhost.\n" +
		"  --help    Show this message.",

	UnrecognizedOne:  "Unrecognized option: %s. Run acr-setup-studio-companion.exe --help to see the supported options.",
	UnrecognizedMore: "Unrecognized options: %s. Run acr-setup-studio-companion.exe --help to see the supported options.",
	NotStarted:       "Could not start: %s",
	NoSaveFolder:     "Could not find the game's save folder: %s",
	NoBackupsFolder:  "Could not find the backups folder: %s",
	PortsInUse:       "%s could not start: ports %d, %d and %d are all in use.",
	NotCopied:        "Could not copy the log: %s. The log file is %s.",
	NoExplorer:       "Could not open Explorer: %s. The log file is %s.",
	MinutesNotSaved:  "Could not save the setting: %s. The program keeps %d minutes of driving until it is closed.",
	RunsNotSaved:     "Could not save the setting: %s. The program uses the new runs folder until it is closed.",
	LanguageNotSaved: "Could not save the setting: %s. The program uses the new language until it is closed.",
	MCPNotSaved:      "Could not save the setting: %s. Nothing was changed.",
	StartNotChanged:  "Could not change the start with Windows setting: %s.",
	PickerNotOpened:  "Could not open the folder picker: %s.",
	RunsNotOpened:    "Could not open the runs folder: %s.",
}

var spanish = Texts{
	GameUnknown:   "Juego: desconocido",
	GameRunning:   "Juego: abierto",
	GameClosed:    "Juego: cerrado",
	DrivingKept:   "Conducción guardada: %d minutos…",
	StartWithWin:  "Iniciar con Windows",
	EnableMCP:     "Activar MCP (experimental)",
	Language:      "Idioma",
	SystemDefault: "Predeterminado del sistema",
	OpenSite:      "Abrir ACR Setup Studio",
	OpenBackups:   "Abrir la carpeta de copias de seguridad",
	SelectRuns:    "Seleccionar carpeta de pasadas…",
	OpenRuns:      "Abrir la carpeta de pasadas",
	CopyLog:       "Copiar las últimas líneas del registro",
	ShowLog:       "Mostrar el archivo de registro en el Explorador",
	Quit:          "Salir",

	KeepLabel: "Minutos de conducción que se guardan (de 15 a 60):",
	KeepNote1: "Solo cuenta la conducción. El tiempo en los menús o con el juego cerrado no borra nada.",
	KeepNote2: "Un tiempo más corto borra al instante la conducción más antigua.",
	OK:        "Aceptar",
	Cancel:    "Cancelar",

	ChooseRuns: "Elige la carpeta de pasadas",

	AlreadyRunning: "%s ya está abierto. Su icono está junto al reloj. Si no lo ves, haz clic en la flecha pequeña (^) que hay junto al reloj.",
	LogCopied:      "Las últimas líneas del registro están copiadas. Pégalas en tu mensaje.",
	Help: "Uso: acr-setup-studio-companion.exe [opciones]\n" +
		"\n" +
		"Opciones:\n" +
		"  --dev     Responde también a páginas servidas desde localhost.\n" +
		"  --help    Muestra este mensaje.",

	UnrecognizedOne:  "Opción no reconocida: %s. Ejecuta acr-setup-studio-companion.exe --help para ver las opciones disponibles.",
	UnrecognizedMore: "Opciones no reconocidas: %s. Ejecuta acr-setup-studio-companion.exe --help para ver las opciones disponibles.",
	NotStarted:       "No se ha podido iniciar: %s",
	NoSaveFolder:     "No se ha encontrado la carpeta de guardado del juego: %s",
	NoBackupsFolder:  "No se ha encontrado la carpeta de copias de seguridad: %s",
	PortsInUse:       "%s no se ha podido iniciar: los puertos %d, %d y %d están en uso.",
	NotCopied:        "No se ha podido copiar el registro: %s. El archivo de registro es %s.",
	NoExplorer:       "No se ha podido abrir el Explorador: %s. El archivo de registro es %s.",
	MinutesNotSaved:  "No se ha podido guardar el ajuste: %s. El programa guarda %d minutos de conducción hasta que se cierre.",
	RunsNotSaved:     "No se ha podido guardar el ajuste: %s. El programa usa la nueva carpeta de pasadas hasta que se cierre.",
	LanguageNotSaved: "No se ha podido guardar el ajuste: %s. El programa usa el nuevo idioma hasta que se cierre.",
	MCPNotSaved:      "No se ha podido guardar el ajuste: %s. No se ha cambiado nada.",
	StartNotChanged:  "No se ha podido cambiar el ajuste de inicio con Windows: %s.",
	PickerNotOpened:  "No se ha podido abrir el selector de carpetas: %s.",
	RunsNotOpened:    "No se ha podido abrir la carpeta de pasadas: %s.",
}

var japanese = Texts{
	GameUnknown:   "ゲーム：不明",
	GameRunning:   "ゲーム：起動中",
	GameClosed:    "ゲーム：停止中",
	DrivingKept:   "走行の保持：%d分…",
	StartWithWin:  "Windowsの起動時に自動で起動",
	EnableMCP:     "MCPを有効にする（試験的機能）",
	Language:      "言語",
	SystemDefault: "システムの既定",
	OpenSite:      "ACR Setup Studioを開く",
	OpenBackups:   "バックアップフォルダーを開く",
	SelectRuns:    "走行フォルダーを選択…",
	OpenRuns:      "走行フォルダーを開く",
	CopyLog:       "最近のログをコピー",
	ShowLog:       "ログファイルをエクスプローラーで表示",
	Quit:          "終了",

	KeepLabel: "保持する走行時間（15～60分）：",
	KeepNote1: "カウントされるのは走行時間だけです。メニューにいる時間やゲームを閉じている時間では、何も消えません。",
	KeepNote2: "時間を短くすると、古い走行がすぐに消えます。",
	OK:        "OK",
	Cancel:    "キャンセル",

	ChooseRuns: "走行フォルダーを選択してください",

	AlreadyRunning: "%sはすでに起動しています。アイコンは時計の横にあります。見えない場合は、時計の横の小さな矢印（^）をクリックしてください。",
	LogCopied:      "最近のログをコピーしました。メッセージに貼り付けてください。",
	Help: "使い方：acr-setup-studio-companion.exe [オプション]\n" +
		"\n" +
		"オプション：\n" +
		"  --dev     localhostから配信されるページにも応答します。\n" +
		"  --help    このメッセージを表示します。",

	UnrecognizedOne:  "不明なオプションです：%s。使用できるオプションは acr-setup-studio-companion.exe --help で確認できます。",
	UnrecognizedMore: "不明なオプションです：%s。使用できるオプションは acr-setup-studio-companion.exe --help で確認できます。",
	NotStarted:       "起動できませんでした：%s",
	NoSaveFolder:     "ゲームのセーブフォルダーが見つかりませんでした：%s",
	NoBackupsFolder:  "バックアップフォルダーが見つかりませんでした：%s",
	PortsInUse:       "%sを起動できませんでした：ポート%d、%d、%dがすべて使用中です。",
	NotCopied:        "ログをコピーできませんでした：%s。ログファイルは %s です。",
	NoExplorer:       "エクスプローラーを開けませんでした：%s。ログファイルは %s です。",
	MinutesNotSaved:  "設定を保存できませんでした：%s。プログラムを終了するまでは、%d分間の走行を保持します。",
	RunsNotSaved:     "設定を保存できませんでした：%s。プログラムを終了するまでは、新しい走行フォルダーを使います。",
	LanguageNotSaved: "設定を保存できませんでした：%s。プログラムを終了するまでは、新しい言語を使います。",
	MCPNotSaved:      "設定を保存できませんでした：%s。何も変更されていません。",
	StartNotChanged:  "Windowsの起動時に自動で起動する設定を変更できませんでした：%s。",
	PickerNotOpened:  "フォルダーの選択画面を開けませんでした：%s。",
	RunsNotOpened:    "走行フォルダーを開けませんでした：%s。",
}

// In French a no-break space (U+00A0) stands before : ; ? ! and inside « ».
var french = Texts{
	GameUnknown:   "Jeu : inconnu",
	GameRunning:   "Jeu : ouvert",
	GameClosed:    "Jeu : fermé",
	DrivingKept:   "Conduite gardée : %d minutes…",
	StartWithWin:  "Lancer au démarrage de Windows",
	EnableMCP:     "Activer MCP (expérimental)",
	Language:      "Langue",
	SystemDefault: "Langue du système",
	OpenSite:      "Ouvrir ACR Setup Studio",
	OpenBackups:   "Ouvrir le dossier des copies de sauvegarde",
	SelectRuns:    "Choisir le dossier des passages…",
	OpenRuns:      "Ouvrir le dossier des passages",
	CopyLog:       "Copier les dernières lignes du journal",
	ShowLog:       "Afficher le fichier journal dans l'Explorateur",
	Quit:          "Quitter",

	KeepLabel: "Minutes de conduite à garder (de 15 à 60) :",
	KeepNote1: "Seule la conduite compte. Le temps passé dans les menus, ou avec le jeu fermé, n'efface rien.",
	KeepNote2: "Une durée plus courte efface aussitôt la conduite la plus ancienne.",
	OK:        "OK",
	Cancel:    "Annuler",

	ChooseRuns: "Choisissez le dossier des passages",

	AlreadyRunning: "%s est déjà ouvert. Son icône est à côté de l'horloge. Si vous ne la voyez pas, cliquez sur la petite flèche (^) à côté de l'horloge.",
	LogCopied:      "Les dernières lignes du journal sont copiées. Collez-les dans votre message.",
	Help: "Utilisation : acr-setup-studio-companion.exe [options]\n" +
		"\n" +
		"Options :\n" +
		"  --dev     Répond aussi aux pages servies depuis localhost.\n" +
		"  --help    Affiche ce message.",

	UnrecognizedOne:  "Option non reconnue : %s. Lancez acr-setup-studio-companion.exe --help pour voir les options possibles.",
	UnrecognizedMore: "Options non reconnues : %s. Lancez acr-setup-studio-companion.exe --help pour voir les options possibles.",
	NotStarted:       "Impossible de démarrer : %s",
	NoSaveFolder:     "Le dossier de sauvegarde du jeu est introuvable : %s",
	NoBackupsFolder:  "Le dossier des copies de sauvegarde est introuvable : %s",
	PortsInUse:       "%s n'a pas pu démarrer : les ports %d, %d et %d sont tous utilisés.",
	NotCopied:        "Impossible de copier le journal : %s. Le fichier journal est %s.",
	NoExplorer:       "Impossible d'ouvrir l'Explorateur : %s. Le fichier journal est %s.",
	MinutesNotSaved:  "Impossible d'enregistrer le réglage : %s. Le programme garde %d minutes de conduite jusqu'à sa fermeture.",
	RunsNotSaved:     "Impossible d'enregistrer le réglage : %s. Le programme utilise le nouveau dossier des passages jusqu'à sa fermeture.",
	LanguageNotSaved: "Impossible d'enregistrer le réglage : %s. Le programme utilise la nouvelle langue jusqu'à sa fermeture.",
	MCPNotSaved:      "Impossible d'enregistrer le réglage : %s. Rien n'a été modifié.",
	StartNotChanged:  "Impossible de changer le réglage du lancement au démarrage de Windows : %s.",
	PickerNotOpened:  "Impossible d'ouvrir la fenêtre de choix du dossier : %s.",
	RunsNotOpened:    "Impossible d'ouvrir le dossier des passages : %s.",
}

var german = Texts{
	GameUnknown:   "Spiel: unbekannt",
	GameRunning:   "Spiel: geöffnet",
	GameClosed:    "Spiel: geschlossen",
	DrivingKept:   "Behaltene Fahrzeit: %d Minuten…",
	StartWithWin:  "Mit Windows starten",
	EnableMCP:     "MCP aktivieren (experimentell)",
	Language:      "Sprache",
	SystemDefault: "Systemsprache",
	OpenSite:      "ACR Setup Studio öffnen",
	OpenBackups:   "Sicherungsordner öffnen",
	SelectRuns:    "Fahrtenordner auswählen…",
	OpenRuns:      "Fahrtenordner öffnen",
	CopyLog:       "Letzte Protokollzeilen kopieren",
	ShowLog:       "Protokolldatei im Explorer anzeigen",
	Quit:          "Beenden",

	KeepLabel: "Minuten Fahrzeit, die behalten werden (15 bis 60):",
	KeepNote1: "Nur das Fahren zählt. Zeit in den Menüs oder bei geschlossenem Spiel löscht nichts.",
	KeepNote2: "Eine kürzere Zeit löscht die älteste Fahrzeit sofort.",
	OK:        "OK",
	Cancel:    "Abbrechen",

	ChooseRuns: "Wähle den Fahrtenordner",

	AlreadyRunning: "%s läuft bereits. Das Symbol ist neben der Uhr. Wenn du es nicht siehst, klicke auf den kleinen Pfeil (^) neben der Uhr.",
	LogCopied:      "Die letzten Protokollzeilen sind kopiert. Füge sie in deine Nachricht ein.",
	Help: "Aufruf: acr-setup-studio-companion.exe [Optionen]\n" +
		"\n" +
		"Optionen:\n" +
		"  --dev     Antwortet auch Seiten, die von localhost kommen.\n" +
		"  --help    Zeigt diese Meldung an.",

	UnrecognizedOne:  "Unbekannte Option: %s. Starte acr-setup-studio-companion.exe --help, um die möglichen Optionen zu sehen.",
	UnrecognizedMore: "Unbekannte Optionen: %s. Starte acr-setup-studio-companion.exe --help, um die möglichen Optionen zu sehen.",
	NotStarted:       "Start nicht möglich: %s",
	NoSaveFolder:     "Der Speicherordner des Spiels wurde nicht gefunden: %s",
	NoBackupsFolder:  "Der Sicherungsordner wurde nicht gefunden: %s",
	PortsInUse:       "%s konnte nicht starten: Die Ports %d, %d und %d sind alle belegt.",
	NotCopied:        "Das Protokoll konnte nicht kopiert werden: %s. Die Protokolldatei ist %s.",
	NoExplorer:       "Der Explorer konnte nicht geöffnet werden: %s. Die Protokolldatei ist %s.",
	MinutesNotSaved:  "Die Einstellung konnte nicht gespeichert werden: %s. Das Programm behält %d Minuten Fahrzeit, bis es geschlossen wird.",
	RunsNotSaved:     "Die Einstellung konnte nicht gespeichert werden: %s. Das Programm verwendet den neuen Fahrtenordner, bis es geschlossen wird.",
	LanguageNotSaved: "Die Einstellung konnte nicht gespeichert werden: %s. Das Programm verwendet die neue Sprache, bis es geschlossen wird.",
	MCPNotSaved:      "Die Einstellung konnte nicht gespeichert werden: %s. Es wurde nichts geändert.",
	StartNotChanged:  "Die Einstellung zum Start mit Windows konnte nicht geändert werden: %s.",
	PickerNotOpened:  "Das Fenster zur Ordnerauswahl konnte nicht geöffnet werden: %s.",
	RunsNotOpened:    "Der Fahrtenordner konnte nicht geöffnet werden: %s.",
}

var italian = Texts{
	GameUnknown:   "Gioco: sconosciuto",
	GameRunning:   "Gioco: aperto",
	GameClosed:    "Gioco: chiuso",
	DrivingKept:   "Guida conservata: %d minuti…",
	StartWithWin:  "Avvia con Windows",
	EnableMCP:     "Attiva MCP (sperimentale)",
	Language:      "Lingua",
	SystemDefault: "Lingua di sistema",
	OpenSite:      "Apri ACR Setup Studio",
	OpenBackups:   "Apri la cartella delle copie di sicurezza",
	SelectRuns:    "Seleziona la cartella dei passaggi…",
	OpenRuns:      "Apri la cartella dei passaggi",
	CopyLog:       "Copia le ultime righe del registro",
	ShowLog:       "Mostra il file di registro in Esplora file",
	Quit:          "Esci",

	KeepLabel: "Minuti di guida da conservare (da 15 a 60):",
	KeepNote1: "Conta solo la guida. Il tempo nei menu, o con il gioco chiuso, non cancella nulla.",
	KeepNote2: "Un tempo più breve cancella subito la guida più vecchia.",
	OK:        "OK",
	Cancel:    "Annulla",

	ChooseRuns: "Scegli la cartella dei passaggi",

	AlreadyRunning: "%s è già aperto. La sua icona è accanto all'orologio. Se non la vedi, fai clic sulla piccola freccia (^) accanto all'orologio.",
	LogCopied:      "Le ultime righe del registro sono copiate. Incollale nel tuo messaggio.",
	Help: "Uso: acr-setup-studio-companion.exe [opzioni]\n" +
		"\n" +
		"Opzioni:\n" +
		"  --dev     Risponde anche alle pagine servite da localhost.\n" +
		"  --help    Mostra questo messaggio.",

	UnrecognizedOne:  "Opzione non riconosciuta: %s. Esegui acr-setup-studio-companion.exe --help per vedere le opzioni disponibili.",
	UnrecognizedMore: "Opzioni non riconosciute: %s. Esegui acr-setup-studio-companion.exe --help per vedere le opzioni disponibili.",
	NotStarted:       "Impossibile avviare il programma: %s",
	NoSaveFolder:     "Impossibile trovare la cartella dei salvataggi del gioco: %s",
	NoBackupsFolder:  "Impossibile trovare la cartella delle copie di sicurezza: %s",
	PortsInUse:       "Impossibile avviare %s: le porte %d, %d e %d sono tutte in uso.",
	NotCopied:        "Impossibile copiare il registro: %s. Il file di registro è %s.",
	NoExplorer:       "Impossibile aprire Esplora file: %s. Il file di registro è %s.",
	MinutesNotSaved:  "Impossibile salvare l'impostazione: %s. Il programma conserva %d minuti di guida finché non viene chiuso.",
	RunsNotSaved:     "Impossibile salvare l'impostazione: %s. Il programma usa la nuova cartella dei passaggi finché non viene chiuso.",
	LanguageNotSaved: "Impossibile salvare l'impostazione: %s. Il programma usa la nuova lingua finché non viene chiuso.",
	MCPNotSaved:      "Impossibile salvare l'impostazione: %s. Non è stato modificato nulla.",
	StartNotChanged:  "Impossibile cambiare l'impostazione di avvio con Windows: %s.",
	PickerNotOpened:  "Impossibile aprire la finestra di scelta della cartella: %s.",
	RunsNotOpened:    "Impossibile aprire la cartella dei passaggi: %s.",
}

var chinese = Texts{
	GameUnknown:   "游戏：未知",
	GameRunning:   "游戏：正在运行",
	GameClosed:    "游戏：已关闭",
	DrivingKept:   "保留的驾驶：%d 分钟…",
	StartWithWin:  "随 Windows 启动",
	EnableMCP:     "启用 MCP（实验性）",
	Language:      "语言",
	SystemDefault: "系统默认",
	OpenSite:      "打开 ACR Setup Studio",
	OpenBackups:   "打开备份文件夹",
	SelectRuns:    "选择行驶文件夹…",
	OpenRuns:      "打开行驶文件夹",
	CopyLog:       "复制最近的日志",
	ShowLog:       "在文件资源管理器中显示日志文件",
	Quit:          "退出",

	KeepLabel: "保留的驾驶分钟数（15 到 60）：",
	KeepNote1: "只计算驾驶时间。在菜单中或游戏关闭时，不会删除任何内容。",
	KeepNote2: "缩短时间会立即删除最早的驾驶。",
	OK:        "确定",
	Cancel:    "取消",

	ChooseRuns: "选择行驶文件夹",

	AlreadyRunning: "%s 已在运行。它的图标在时钟旁边。如果看不到，请点击时钟旁边的小箭头（^）。",
	LogCopied:      "已复制最近的日志。请将其粘贴到你的消息中。",
	Help: "用法：acr-setup-studio-companion.exe [选项]\n" +
		"\n" +
		"选项：\n" +
		"  --dev     同时响应来自 localhost 的页面。\n" +
		"  --help    显示此消息。",

	UnrecognizedOne:  "无法识别的选项：%s。运行 acr-setup-studio-companion.exe --help 可查看支持的选项。",
	UnrecognizedMore: "无法识别的选项：%s。运行 acr-setup-studio-companion.exe --help 可查看支持的选项。",
	NotStarted:       "无法启动：%s",
	NoSaveFolder:     "找不到游戏的存档文件夹：%s",
	NoBackupsFolder:  "找不到备份文件夹：%s",
	PortsInUse:       "%s 无法启动：端口 %d、%d 和 %d 均被占用。",
	NotCopied:        "无法复制日志：%s。日志文件是 %s。",
	NoExplorer:       "无法打开文件资源管理器：%s。日志文件是 %s。",
	MinutesNotSaved:  "无法保存设置：%s。在关闭之前，程序会保留 %d 分钟的驾驶。",
	RunsNotSaved:     "无法保存设置：%s。在关闭之前，程序会使用新的行驶文件夹。",
	LanguageNotSaved: "无法保存设置：%s。在关闭之前，程序会使用新的语言。",
	MCPNotSaved:      "无法保存设置：%s。未做任何更改。",
	StartNotChanged:  "无法更改随 Windows 启动的设置：%s。",
	PickerNotOpened:  "无法打开文件夹选择窗口：%s。",
	RunsNotOpened:    "无法打开行驶文件夹：%s。",
}
