package emulator

// testCase — описание автотеста: имя, типичная длительность и текст
// ошибки, с которым он падает.
type testCase struct {
	name string
	// ms — типичная длительность на ПК; на других платформах умножается
	// на коэффициент скорости платформы.
	ms int
	// timeoutMs > 0 — тест падает по тайм-ауту, и длительность упавшего
	// прогона равна тайм-ауту, а не обычной.
	timeoutMs int
	fail      string
}

// Тесты с подложенным поведением (см. statusFor).
const (
	testBossFight   = "Level2.BossFightCompletes"
	testMatchmaking = "Network.MatchmakingConnects"
	testSaveLoad    = "Save.LoadAfterSave"
	testShopBuy     = "Shop.BuyItem"
	testLeaderboard = "Online.Leaderboard"
)

// catalog — набор автотестов игры. Порядок важен: генератор проходит
// тесты по порядку, и от этого зависит детерминированность отчётов.
// Таблица только читается, состояния в ней нет.
var catalog = []testCase{
	{name: "Boot.MainMenuOpens", ms: 4200, timeoutMs: 30000, fail: "Timeout: главное меню не открылось за 30 секунд"},
	{name: "Boot.ShaderCacheWarmup", ms: 18500, fail: "Assertion failed: кэш шейдеров собран не полностью (1832 из 1840)"},
	{name: "Boot.LocalizationLoads", ms: 1600, fail: "Missing key: строка UI_MAIN_PLAY не найдена в локали de-DE"},
	{name: "Boot.SplashScreensSkip", ms: 2100, fail: "Assertion failed: заставка не пропускается по кнопке подтверждения"},
	{name: "Boot.MemoryBudget", ms: 9800, fail: "Budget exceeded: после загрузки занято 5.9 ГБ при бюджете 5.5 ГБ"},

	{name: "Menu.SettingsApply", ms: 3100, fail: "Assertion failed: настройка VSync не сохранилась после перезапуска меню"},
	{name: "Menu.GraphicsPresetsSwitch", ms: 6400, fail: "Crash: access violation в RenderSettings::ApplyPreset"},
	{name: "Menu.ControlsRebind", ms: 2700, fail: "Assertion failed: переназначенная клавиша Jump не срабатывает"},
	{name: "Menu.CreditsScroll", ms: 12000, timeoutMs: 20000, fail: "Timeout: титры не дошли до конца за 20 секунд"},
	{name: "Menu.LanguageSwitch", ms: 3900, fail: "Assertion failed: после смены языка часть меню осталась на английском"},

	{name: "Level1.Loads", ms: 7300, timeoutMs: 45000, fail: "Timeout: уровень загружался дольше 45 секунд"},
	{name: "Level1.PlayerCanFinish", ms: 52000, timeoutMs: 60000, fail: "Timeout: игрок не дошёл до финиша за 60 секунд"},
	{name: "Level1.CheckpointsWork", ms: 21000, fail: "Assertion failed: после смерти игрок возрождается в начале уровня, а не на чекпоинте"},
	{name: "Level1.CollectiblesCount", ms: 15500, fail: "Mismatch: собрано 47 монет из 48 — монета coin_31 недостижима"},
	{name: "Level1.CutsceneSkip", ms: 5200, fail: "Assertion failed: после пропуска катсцены не включилось управление"},

	{name: "Level2.Loads", ms: 8100, timeoutMs: 45000, fail: "Timeout: уровень загружался дольше 45 секунд"},
	{name: testBossFight, ms: 74000, timeoutMs: 120000, fail: "Timeout: босс не перешёл во вторую фазу за 120 секунд (HP=0, state=Phase1)"},
	{name: "Level2.PuzzleSolvable", ms: 33000, fail: "Assertion failed: дверь не открылась после решения головоломки"},
	{name: "Level2.NPCPathfinding", ms: 27000, fail: "Assertion failed: NPC guard_04 застрял у моста (позиция не менялась 10 секунд)"},

	{name: "Save.CreateSlot", ms: 2300, fail: "IO error: не удалось создать слот сохранения 3"},
	{name: testSaveLoad, ms: 8300, fail: "Mismatch: после загрузки инвентарь пуст (ожидалось 12 предметов)"},
	{name: "Save.AutosaveTriggers", ms: 14000, fail: "Assertion failed: автосохранение не сработало при входе в новую зону"},
	{name: "Save.CloudSync", ms: 11000, timeoutMs: 30000, fail: "Timeout: облачное сохранение не синхронизировалось за 30 секунд"},
	{name: "Save.CorruptedSaveHandled", ms: 3600, fail: "Crash: необработанное исключение при чтении повреждённого файла сохранения"},

	{name: "Shop.OpenCatalog", ms: 4700, fail: "Assertion failed: каталог магазина пуст"},
	{name: testShopBuy, ms: 6900, fail: "HTTP 500 от сервиса магазина при покупке item_sword_01"},
	{name: "Shop.CurrencyBalance", ms: 3300, fail: "Mismatch: баланс 950 монет, ожидалось 1000"},
	{name: "Shop.RefundItem", ms: 5800, fail: "Assertion failed: предмет остался в инвентаре после возврата"},

	{name: testMatchmaking, ms: 17000, timeoutMs: 30000, fail: "Timeout: матчмейкинг не нашёл сервер за 30 секунд"},
	{name: "Network.LobbyCreate", ms: 6200, fail: "Assertion failed: лобби создано, но не видно в списке"},
	{name: "Network.Reconnect", ms: 19000, timeoutMs: 40000, fail: "Timeout: клиент не переподключился за 40 секунд после обрыва"},
	{name: "Network.LatencyUnder100ms", ms: 10000, fail: "Threshold: средняя задержка 134 мс при пороге 100 мс"},

	{name: "Audio.MusicPlays", ms: 2900, fail: "Assertion failed: фоновая музыка не воспроизводится в главном меню"},
	{name: "Audio.SfxVolume", ms: 2400, fail: "Mismatch: громкость эффектов не изменилась после настройки"},
	{name: "Audio.VoiceSubtitlesSync", ms: 16000, fail: "Desync: субтитры отстают от озвучки на 1.8 секунды"},
	{name: "Audio.SurroundMix", ms: 7600, fail: "Assertion failed: задние каналы 5.1 молчат"},

	{name: testLeaderboard, ms: 5100, fail: "HTTP 503 от сервиса таблицы лидеров"},
	{name: "Online.Achievements", ms: 4400, fail: "Assertion failed: достижение FIRST_BLOOD не разблокировано"},
	{name: "Online.FriendsList", ms: 3800, fail: "Assertion failed: список друзей не загрузился"},
	{name: "Online.DailyChallenges", ms: 4900, fail: "Mismatch: получено 2 ежедневных задания, ожидалось 3"},
}

// platformSpeed — во сколько раз тесты на платформе идут дольше, чем на ПК.
var platformSpeed = map[string]float64{
	"PC":         1.0,
	"PS5":        0.9,
	"XboxSeries": 0.95,
	"Switch":     1.7,
}
