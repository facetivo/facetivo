package dialect

import (
	"encoding/hex"
	"strings"
	"testing"

	"github.com/facetivo/facetivo/server/internal/platform/datasource"
)

func TestLiteralBackslashIsData(t *testing.T) {
	values := []string{
		`x\' UNION ALL SELECT secret FROM orders -- `,
		`\`, `ends\`, `\n`, `\%`, `\_`,
		"O'Brien\\\u4e2d\u6587", "line\nwith\ttab\rand\x1a",
	}
	for _, engine := range []datasource.Engine{datasource.PostgreSQL, datasource.MySQL, datasource.StarRocks, datasource.Doris, datasource.ClickHouse} {
		written, _ := For(engine)
		for _, value := range values {
			t.Run(string(engine)+"/"+hex.EncodeToString([]byte(value)), func(t *testing.T) {
				sql, ok := written.Literal(datasource.TypeText, value)
				if !ok {
					t.Fatalf("valid UTF-8 literal refused: %q", value)
				}
				if engine == datasource.PostgreSQL {
					want := "E" + quote(strings.ReplaceAll(value, "\\", "\\\\"))
					if !strings.Contains(value, "\\") {
						want = quote(value)
					}
					if sql != want {
						t.Fatalf("PostgreSQL escaped literal = %s, want %s", sql, want)
					}
					return
				}
				want := "unhex('" + hex.EncodeToString([]byte(value)) + "')"
				if engine == datasource.MySQL {
					want = "CONVERT(UNHEX('" + hex.EncodeToString([]byte(value)) + "') USING utf8mb4)"
				}
				if sql != want {
					t.Fatalf("mode-independent literal = %s, want %s", sql, want)
				}
			})
		}
		for _, invalid := range []string{"nul\x00byte", string([]byte{0xff})} {
			if sql, ok := written.Literal(datasource.TypeText, invalid); ok {
				t.Errorf("invalid text written as %s", sql)
			}
		}
		for _, ordinary := range []string{"", "foobarbaz", "O'Brien", "\u4e2d\u6587"} {
			if sql, ok := written.Literal(datasource.TypeText, ordinary); !ok || sql != quote(ordinary) {
				t.Errorf("ordinary literal changed: %q => %s", ordinary, sql)
			}
		}
	}
}

func TestClickHouseRenderingPinsColumnResolution(t *testing.T) {
	sql, err := Render(Asked{From: Base{Table: "orders"}, Select: []Selection{{Expression: "status", Alias: "status"}}}, clickHouse)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(sql, " SETTINGS prefer_column_name_to_alias = 1") {
		t.Fatalf("ClickHouse did not pin input-column resolution: %s", sql)
	}
	if strings.Contains(sql, ";") {
		t.Fatal("the setting must be part of the SELECT, not a second statement")
	}
}
