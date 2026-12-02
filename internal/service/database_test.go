package service

import (
	"strings"
	"testing"

	"nereusdb/internal/sqlkit"
)

func TestBuildDatabaseStatements(t *testing.T) {
	dialect := sqlkit.For("mysql")

	tests := []struct {
		name       string
		req        DatabaseRequest
		action     string
		want       string
		wantErrSub string
	}{
		{
			name:   "新建库带字符集与排序规则",
			req:    DatabaseRequest{Name: "shop", Charset: "utf8mb4", Collation: "utf8mb4_general_ci"},
			action: DatabaseCreate,
			want:   "CREATE DATABASE `shop` CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci",
		},
		{
			name:   "新建库不带选项沿用服务器默认值",
			req:    DatabaseRequest{Name: "shop"},
			action: DatabaseCreate,
			want:   "CREATE DATABASE `shop`",
		},
		{
			name:   "库名含引号时转义",
			req:    DatabaseRequest{Name: "a`b"},
			action: DatabaseCreate,
			want:   "CREATE DATABASE `a``b`",
		},
		{
			name:   "修改字符集",
			req:    DatabaseRequest{Name: "shop", Charset: "latin1"},
			action: DatabaseAlter,
			want:   "ALTER DATABASE `shop` CHARACTER SET latin1",
		},
		{
			name:   "删除库",
			req:    DatabaseRequest{Name: "shop"},
			action: DatabaseDrop,
			want:   "DROP DATABASE `shop`",
		},
		{
			name:       "库名不能为空",
			req:        DatabaseRequest{Name: "  "},
			action:     DatabaseCreate,
			wantErrSub: "库名不能为空",
		},
		{
			name:       "库名超长",
			req:        DatabaseRequest{Name: strings.Repeat("a", 65)},
			action:     DatabaseCreate,
			wantErrSub: "64",
		},
		{
			name:       "字符集不合法",
			req:        DatabaseRequest{Name: "shop", Charset: "utf8mb4; DROP DATABASE x"},
			action:     DatabaseCreate,
			wantErrSub: "不合法",
		},
		{
			name:       "内置库不能删除",
			req:        DatabaseRequest{Name: "mysql"},
			action:     DatabaseDrop,
			wantErrSub: "不允许删除",
		},
		{
			name:       "内置库不能修改",
			req:        DatabaseRequest{Name: "sys", Charset: "utf8mb4"},
			action:     DatabaseAlter,
			wantErrSub: "不允许修改",
		},
		{
			name:       "修改时至少一项变化",
			req:        DatabaseRequest{Name: "shop"},
			action:     DatabaseAlter,
			wantErrSub: "至少",
		},
		{
			name:       "未知动作",
			req:        DatabaseRequest{Name: "shop"},
			action:     "rename",
			wantErrSub: "未知的库操作",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			statements, err := buildDatabaseStatements(dialect, tc.req, tc.action)
			if tc.wantErrSub != "" {
				if err == nil {
					t.Fatalf("期望报错包含 %q，实际成功：%v", tc.wantErrSub, statements)
				}
				if !strings.Contains(err.Error(), tc.wantErrSub) {
					t.Fatalf("错误信息不含 %q：%v", tc.wantErrSub, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("生成语句失败：%v", err)
			}
			if len(statements) != 1 || statements[0] != tc.want {
				t.Fatalf("语句不符合预期：%v，期望 %q", statements, tc.want)
			}
		})
	}
}
