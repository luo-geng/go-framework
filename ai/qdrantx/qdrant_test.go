package qdrantx

import (
	"context"
	"testing"
)

func TestDocIDsFilter(t *testing.T) {
	f := docIDsFilter([]string{"d1", "d2"})
	if len(f.Must) != 1 {
		t.Fatalf("应仅 1 个 must 条件: %+v", f)
	}
	m := f.Must[0].GetField()
	if m == nil || m.GetKey() != "doc_id" {
		t.Fatalf("过滤字段应为 doc_id: %+v", f.Must[0])
	}
	kws := m.GetMatch().GetKeywords()
	if kws == nil || len(kws.GetStrings()) != 2 || kws.GetStrings()[0] != "d1" || kws.GetStrings()[1] != "d2" {
		t.Fatalf("MatchAny 值异常: %+v", m.GetMatch())
	}
}

func TestSetPayloadByDocIDsEmptySkipsClient(t *testing.T) {
	q := &Qdrant{Addr: "127.0.0.1:1", Collection: "c"}
	if err := q.SetPayloadByDocIDs(context.Background(), nil, "kb1"); err != nil {
		t.Fatalf("空 docIDs 应直接返回 nil，实际: %v", err)
	}
}
