package contract

import (
	"strings"
	"testing"
)

// 合法包：status ok、data 非空、provider 写明。字段全部来自 C06 外壳。
const validPacket = `{
  "layer": "live",
  "provider": "东财",
  "projection": "quotes",
  "params": {"codes": ["sh600000"]},
  "as_of": "2026-11-10 15:00:00",
  "fetched_at": "2026-11-10 15:00:03",
  "status": "ok",
  "errors": {},
  "note": null,
  "units": {"price": "元", "pct": "百分数（3.5 表示 3.5%）"},
  "data": [{"code": "sh600000", "price": 10.5}]
}`

func TestValidatePacketAcceptsValidShell(t *testing.T) {
	if _, err := PacketSchemaPath(); err != nil {
		t.Fatalf("找不到 packet.schema.json：%v", err)
	}
	if err := ValidatePacket([]byte(validPacket)); err != nil {
		t.Fatalf("合法包没通过 schema：%v", err)
	}
}

func TestValidatePacketRejects(t *testing.T) {
	cases := []struct {
		name string
		edit func(string) string
		want string
	}{
		{
			name: "缺 layer",
			edit: func(s string) string { return strings.Replace(s, `"layer": "live",`, "", 1) },
			want: "layer",
		},
		{
			name: "status 写了 Go 现役的 error",
			edit: func(s string) string { return strings.Replace(s, `"status": "ok"`, `"status": "error"`, 1) },
			want: "status",
		},
		{
			name: "as_of 是 YYYYMMDD",
			edit: func(s string) string {
				return strings.Replace(s, `"as_of": "2026-11-10 15:00:00"`, `"as_of": "20261110"`, 1)
			},
			want: "as_of",
		},
		{
			name: "unavailable 却带 data",
			edit: func(s string) string {
				return strings.Replace(s, `"status": "ok"`, `"status": "unavailable"`, 1)
			},
			want: "data",
		},
		{
			name: "provider 为 null 且 note 空着",
			edit: func(s string) string { return strings.Replace(s, `"provider": "东财"`, `"provider": null`, 1) },
			want: "note",
		},
		{
			name: "多出外壳里没有的字段",
			edit: func(s string) string {
				return strings.Replace(s, `"layer": "live",`, `"layer": "live", "source": "东财",`, 1)
			},
			want: "source",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := ValidatePacket([]byte(c.edit(validPacket)))
			if err == nil {
				t.Fatalf("该包应被 schema 拒绝，却通过了")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("错误信息应指向 %q，得到：%v", c.want, err)
			}
		})
	}
}

func TestValidatePacketRejectsBrokenJSON(t *testing.T) {
	if err := ValidatePacket([]byte(`{"layer":`)); err == nil {
		t.Fatal("截断的 JSON 应报错")
	}
}

func TestPacketSchemaPathHonorsEnv(t *testing.T) {
	// 指到不存在的位置时必须报错，不能静默回落到包内相对路径。
	t.Setenv(ContractsDirEnv, t.TempDir())
	if _, err := PacketSchemaPath(); err == nil {
		t.Fatal("GO_STOCK_CONTRACTS_DIR 指向空目录时应报错")
	}
}
