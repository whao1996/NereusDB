package service

import (
	"testing"

	"nereusdb/internal/domain"
	"nereusdb/internal/store"
)

func TestSettingsNormalizeOnSave(t *testing.T) {
	repo := store.NewMemory()
	svc := NewSettingsService(repo)

	settings, err := svc.Get()
	if err != nil {
		t.Fatal(err)
	}
	if settings.DefaultMaxRows <= 0 || settings.PageSize <= 0 {
		t.Fatalf("默认设置不完整：%+v", settings)
	}

	saved, err := svc.Save(domain.Settings{
		DefaultMaxRows: 999999,
		PageSize:       10,
		EditorFontSize: 99,
		ThemeMode:      "neon",
		FontSize:       "huge",
		Language:       "fr",
	})
	if err != nil {
		t.Fatal(err)
	}
	if saved.DefaultMaxRows > 50000 || saved.PageSize < 50 || saved.EditorFontSize > 20 {
		t.Errorf("越界值未被收敛：%+v", saved)
	}
	if saved.ThemeMode != domain.ThemeDark || saved.FontSize != domain.FontMedium || saved.Language != domain.LanguageZH {
		t.Errorf("非法外观枚举未回落到默认值：%+v", saved)
	}

	appearance, err := svc.Save(domain.Settings{
		DefaultMaxRows: 5000,
		PageSize:       200,
		EditorFontSize: 13,
		ThemeMode:      domain.ThemeLight,
		FontSize:       domain.FontLarge,
		Language:       domain.LanguageEN,
	})
	if err != nil {
		t.Fatal(err)
	}
	if appearance.ThemeMode != domain.ThemeLight || appearance.FontSize != domain.FontLarge || appearance.Language != domain.LanguageEN {
		t.Errorf("外观设置未按原值保存：%+v", appearance)
	}

	persisted, err := svc.Get()
	if err != nil {
		t.Fatal(err)
	}
	if persisted.ThemeMode != domain.ThemeLight || persisted.FontSize != domain.FontLarge || persisted.Language != domain.LanguageEN {
		t.Errorf("外观设置未持久化：%+v", persisted)
	}

	if err := repo.SaveSettings(map[string]string{"query.max_rows": "800"}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := svc.Get()
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.DefaultMaxRows != 800 {
		t.Errorf("设置未持久化：%+v", reloaded)
	}
}
