package domain

// ThemeMode 是界面明暗模式，System 表示跟随操作系统。
type ThemeMode string

const (
	ThemeLight  ThemeMode = "light"
	ThemeDark   ThemeMode = "dark"
	ThemeSystem ThemeMode = "system"
)

// FontSize 是界面字号档位。
type FontSize string

const (
	FontSmall  FontSize = "small"
	FontMedium FontSize = "medium"
	FontLarge  FontSize = "large"
)

// Language 是界面语言。
type Language string

const (
	LanguageZH Language = "zh"
	LanguageEN Language = "en"
)

// Settings 是应用级设置，随用户偏好持久化。
type Settings struct {
	// DefaultMaxRows 是查询结果的最大物化行数。
	DefaultMaxRows int `json:"defaultMaxRows"`
	// PageSize 是数据浏览页的每页行数。
	PageSize int `json:"pageSize"`
	// EditorFontSize 是编辑器的字号。
	EditorFontSize float64 `json:"editorFontSize"`
	// ThemeMode 是明暗模式，取 light、dark 或 system。
	ThemeMode ThemeMode `json:"themeMode"`
	// FontSize 是界面字号档位，取 small、medium 或 large。
	FontSize FontSize `json:"fontSize"`
	// Language 是界面语言，取 zh 或 en。
	Language Language `json:"language"`
}

// DefaultSettings 返回默认设置。
func DefaultSettings() Settings {
	return Settings{
		DefaultMaxRows: 5000,
		PageSize:       200,
		EditorFontSize: 12.5,
		ThemeMode:      ThemeDark,
		FontSize:       FontMedium,
		Language:       LanguageZH,
	}
}

// Normalize 把越界值收敛到允许区间，未知的枚举值回落到默认值，
// 避免设置页传入异常数值或拼写错误破坏运行时。
func (s Settings) Normalize() Settings {
	settings := DefaultSettings()

	if s.DefaultMaxRows >= 100 && s.DefaultMaxRows <= 50000 {
		settings.DefaultMaxRows = s.DefaultMaxRows
	}
	if s.PageSize >= 50 && s.PageSize <= 1000 {
		settings.PageSize = s.PageSize
	}
	if s.EditorFontSize >= 10 && s.EditorFontSize <= 20 {
		settings.EditorFontSize = s.EditorFontSize
	}
	settings.ThemeMode = normalizeThemeMode(s.ThemeMode)
	settings.FontSize = normalizeFontSize(s.FontSize)
	settings.Language = normalizeLanguage(s.Language)
	return settings
}

func normalizeThemeMode(mode ThemeMode) ThemeMode {
	switch mode {
	case ThemeLight, ThemeDark, ThemeSystem:
		return mode
	default:
		return ThemeDark
	}
}

func normalizeFontSize(size FontSize) FontSize {
	switch size {
	case FontSmall, FontMedium, FontLarge:
		return size
	default:
		return FontMedium
	}
}

func normalizeLanguage(lang Language) Language {
	switch lang {
	case LanguageZH, LanguageEN:
		return lang
	default:
		return LanguageZH
	}
}
