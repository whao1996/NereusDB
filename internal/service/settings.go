package service

import (
	"strconv"

	"nereusdb/internal/domain"
	"nereusdb/internal/store"
)

const (
	keyMaxRows    = "query.max_rows"
	keyPageSize   = "data.page_size"
	keyFontSize   = "editor.font_size"
	keyThemeMode  = "ui.theme_mode"
	keyUIFontSize = "ui.font_size"
	keyUILanguage = "ui.language"
)

// SettingsService 读写应用设置。
type SettingsService struct {
	repo store.Repository
}

// NewSettingsService 创建设置服务。
func NewSettingsService(repo store.Repository) *SettingsService {
	return &SettingsService{repo: repo}
}

// Get 返回当前设置，缺省或损坏的项回落到默认值。
func (s *SettingsService) Get() (*domain.Settings, error) {
	backend, ok := s.repo.(store.SettingsStore)
	if !ok {
		settings := domain.DefaultSettings()
		return &settings, nil
	}

	values, err := backend.LoadSettings()
	if err != nil {
		return nil, err
	}

	settings := domain.DefaultSettings()
	if value, err := strconv.Atoi(values[keyMaxRows]); err == nil {
		settings.DefaultMaxRows = value
	}
	if value, err := strconv.Atoi(values[keyPageSize]); err == nil {
		settings.PageSize = value
	}
	if value, err := strconv.ParseFloat(values[keyFontSize], 64); err == nil {
		settings.EditorFontSize = value
	}
	if value, ok := values[keyThemeMode]; ok {
		settings.ThemeMode = domain.ThemeMode(value)
	}
	if value, ok := values[keyUIFontSize]; ok {
		settings.FontSize = domain.FontSize(value)
	}
	if value, ok := values[keyUILanguage]; ok {
		settings.Language = domain.Language(value)
	}

	normalized := settings.Normalize()
	return &normalized, nil
}

// Save 校验并持久化设置，返回实际生效的值。
func (s *SettingsService) Save(settings domain.Settings) (*domain.Settings, error) {
	normalized := settings.Normalize()

	backend, ok := s.repo.(store.SettingsStore)
	if !ok {
		return &normalized, nil
	}

	err := backend.SaveSettings(map[string]string{
		keyMaxRows:    strconv.Itoa(normalized.DefaultMaxRows),
		keyPageSize:   strconv.Itoa(normalized.PageSize),
		keyFontSize:   strconv.FormatFloat(normalized.EditorFontSize, 'f', 1, 64),
		keyThemeMode:  string(normalized.ThemeMode),
		keyUIFontSize: string(normalized.FontSize),
		keyUILanguage: string(normalized.Language),
	})
	if err != nil {
		return nil, err
	}
	return &normalized, nil
}
