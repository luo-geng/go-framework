package qdrantx

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"
)

// TestSmoke_全链路 对真实 Qdrant 冒烟：建集合 → 写入标准 uuid 文本 id →
// scroll 对齐（应原样返回带横线文本）→ 两种删除路径。
// 运行：QDRANT_SMOKE_ADDR=10.61.127.119:16334 QDRANT_SMOKE_KEY=123456 go test ./qdrantx -run Smoke -v
func TestSmoke_全链路(t *testing.T) {
	addr := os.Getenv("QDRANT_SMOKE_ADDR")
	if addr == "" {
		t.Skip("未设置 QDRANT_SMOKE_ADDR，跳过真实 Qdrant 冒烟")
	}
	q := &Qdrant{
		Addr:       addr,
		APIKey:     os.Getenv("QDRANT_SMOKE_KEY"),
		Collection: "qdrantx_smoke_tmp",
	}
	defer q.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if err := q.EnsureCollection(ctx, 4); err != nil {
		t.Fatalf("EnsureCollection: %v", err)
	}
	// 幂等：已存在时不报错
	if err := q.EnsureCollection(ctx, 4); err != nil {
		t.Fatalf("EnsureCollection 幂等: %v", err)
	}

	// 标准 uuid 文本（带横线）+ payload doc_id；验证 id 出入参不经任何归一
	chunk1 := "01234567-89ab-cdef-0123-456789abcdef"
	chunk2 := "fedcba98-7654-3210-fedc-ba9876543210"
	docID := "aaaabbbb-cccc-dddd-eeee-ffff00001111"
	err := q.Upsert(ctx, []Point{
		{ID: chunk1, Vector: []float32{1, 0, 0, 0}, Payload: map[string]any{"doc_id": docID, "kb_id": "k1"}},
		{ID: chunk2, Vector: []float32{0, 1, 0, 0}, Payload: map[string]any{"doc_id": docID, "kb_id": "k1"}},
	})
	if err != nil {
		t.Fatalf("Upsert（标准 uuid 文本 id）: %v", err)
	}

	ids, err := q.ScrollDocChunkIDs(ctx, docID)
	if err != nil {
		t.Fatalf("ScrollDocChunkIDs: %v", err)
	}
	slices.Sort(ids)
	want := []string{chunk1, chunk2}
	slices.Sort(want)
	if !slices.Equal(ids, want) {
		t.Fatalf("scroll 结果 = %v，期望 %v", ids, want)
	}

	// 向量检索：kb_id MatchAny 命中 + 最近邻排序；不匹配的 kb 过滤为空
	hits, err := q.Search(ctx, []float32{1, 0, 0, 0}, []string{"k1"}, 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if len(hits) != 2 || hits[0].ID != chunk1 {
		t.Fatalf("Search 结果 = %+v，期望 chunk1 居首共 2 条", hits)
	}
	hits, err = q.Search(ctx, []float32{1, 0, 0, 0}, []string{"k-other"}, 10)
	if err != nil || len(hits) != 0 {
		t.Fatalf("kb 过滤应空: %+v, %v", hits, err)
	}

	// 按 id 删除一条，再按 doc_id 清空
	if err := q.DeleteByIDs(ctx, []string{chunk1}); err != nil {
		t.Fatalf("DeleteByIDs: %v", err)
	}
	ids, err = q.ScrollDocChunkIDs(ctx, docID)
	if err != nil || len(ids) != 1 || ids[0] != chunk2 {
		t.Fatalf("DeleteByIDs 后 scroll = %v, %v", ids, err)
	}
	if err := q.DeleteByDocID(ctx, docID); err != nil {
		t.Fatalf("DeleteByDocID: %v", err)
	}
	ids, err = q.ScrollDocChunkIDs(ctx, docID)
	if err != nil || len(ids) != 0 {
		t.Fatalf("DeleteByDocID 后 scroll = %v, %v", ids, err)
	}
}
