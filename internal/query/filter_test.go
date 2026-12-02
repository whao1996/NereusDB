package query

import (
	"strings"
	"testing"

	"nereusdb/internal/sqlkit"
)

func TestBuildWhere(t *testing.T) {
	dialect := sqlkit.For("mysql")

	tests := []struct {
		name    string
		logic   string
		filters []Filter
		want    string
		wantErr bool
	}{
		{
			name:    "no filters",
			filters: nil,
			want:    "",
		},
		{
			name:  "single equals",
			logic: "and",
			filters: []Filter{
				{Column: "id", Operator: "=", Value: "1"},
			},
			want: " WHERE `id` = '1'",
		},
		{
			name:  "or joins",
			logic: "or",
			filters: []Filter{
				{Column: "name", Operator: "LIKE", Value: "%spring%"},
				{Column: "status", Operator: "!=", Value: "deleted"},
			},
			want: " WHERE `name` LIKE '%spring%' OR `status` != 'deleted'",
		},
		{
			name:  "is null needs no value",
			logic: "and",
			filters: []Filter{
				{Column: "note", Operator: "IS NULL"},
			},
			want: " WHERE `note` IS NULL",
		},
		{
			name:  "operator whitelist",
			logic: "and",
			filters: []Filter{
				{Column: "id", Operator: "DROP", Value: "x"},
			},
			wantErr: true,
		},
		{
			name:  "missing column",
			logic: "and",
			filters: []Filter{
				{Column: " ", Operator: "=", Value: "1"},
			},
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := buildWhere(dialect, tt.logic, tt.filters)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestBuildOrderBy(t *testing.T) {
	dialect := sqlkit.For("mysql")

	got, err := buildOrderBy(dialect, []Sort{
		{Column: "created_at", Desc: true},
		{Column: "id"},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if want := " ORDER BY `created_at` DESC, `id` ASC"; got != want {
		t.Fatalf("got %q, want %q", got, want)
	}

	if got, _ := buildOrderBy(dialect, nil); got != "" {
		t.Fatalf("empty sorts should return empty string, got %q", got)
	}

	if _, err := buildOrderBy(dialect, []Sort{{Column: ""}}); err == nil {
		t.Fatal("missing column should return error")
	}
}

func TestQuoteLiteral(t *testing.T) {
	tests := []struct {
		in   string
		want string
	}{
		{"plain", `'plain'`},
		{"it's", `'it\'s'`},
		{"a\\b", `'a\\b'`},
		{"line1\nline2", `'line1\nline2'`},
		{"x\x00y", `'x\0y'`},
		{"sub\x1Az", `'sub\Zz'`},
	}
	for _, tt := range tests {
		if got := quoteLiteral(tt.in); got != tt.want {
			t.Fatalf("quoteLiteral(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}

func TestBuildPreviewSQLWithFilterAndSort(t *testing.T) {
	dialect := sqlkit.For("mysql")
	got, err := buildPreviewSQL(dialect, "shop", "orders", 200, 0, "and",
		[]Filter{{Column: "status", Operator: "=", Value: "paid"}},
		[]Sort{{Column: "created_at", Desc: true}},
	)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(got, "WHERE `status` = 'paid'") {
		t.Fatalf("missing where clause: %q", got)
	}
	if !strings.Contains(got, "ORDER BY `created_at` DESC") {
		t.Fatalf("missing order by clause: %q", got)
	}
	if !strings.HasSuffix(got, "LIMIT 200 OFFSET 0") && !strings.Contains(got, "LIMIT") {
		t.Fatalf("missing limit clause: %q", got)
	}
}
