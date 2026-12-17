package qdrantx

import (
	"testing"
)

// TestKBFilter 校验 kb_id MatchAny 过滤结构：单条件、字段名 kb_id、值为全部可访问库。
func TestKBFilter(t *testing.T) {
	f := kbFilter([]string{"k1", "k2"})
	if len(f.Must) != 1 {
		t.Fatalf("应仅 1 个 must 条件: %+v", f)
	}
	m := f.Must[0].GetField()
	if m == nil {
		t.Fatalf("条件应为 field match: %+v", f.Must[0])
	}
	if m.GetKey() != "kb_id" {
		t.Fatalf("过滤字段 = %q，期望 kb_id", m.GetKey())
	}
	kws := m.GetMatch().GetKeywords()
	if kws == nil {
		t.Fatalf("应为 MatchAny(Keywords): %+v", m)
	}
	got := kws.GetStrings()
	if len(got) != 2 || got[0] != "k1" || got[1] != "k2" {
		t.Fatalf("MatchAny 值 = %v", got)
	}
}

