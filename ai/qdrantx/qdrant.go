// Package qdrantx 封装 Qdrant 官方 gRPC 客户端的最小操作集：单 collection 设计，
// point id 与 p_doc_chunks.chunk_id 同为标准 uuid 文本（带横线），payload 携带
// kb_id / doc_id / chunk_id。
package qdrantx

import (
	"context"
	"fmt"
	"net"
	"strconv"
	"sync"

	"github.com/qdrant/go-client/qdrant"
)

// Qdrant 向量库客户端；首次调用时惰性建连，进程内复用。
type Qdrant struct {
	Addr       string // gRPC 地址 host:port（如 10.61.127.119:16334）
	APIKey     string
	Collection string
	UseTLS     bool

	once sync.Once
	cli  *qdrant.Client
	err  error
}

// Point 写入向量库的最小单元。
type Point struct {
	ID      string
	Vector  []float32
	Payload map[string]any
}

// client 惰性建连（sync.Once 保证并发安全且只建一次）。
func (q *Qdrant) client() (*qdrant.Client, error) {
	q.once.Do(func() {
		host, portStr, err := net.SplitHostPort(q.Addr)
		if err != nil {
			// 无端口时按 gRPC 默认 6334
			host, portStr = q.Addr, "6334"
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || host == "" {
			q.err = fmt.Errorf("qdrant 地址非法 %q: %v", q.Addr, err)
			return
		}
		q.cli, q.err = qdrant.NewClient(&qdrant.Config{
			Host:   host,
			Port:   port,
			APIKey: q.APIKey,
			UseTLS: q.UseTLS,
		})
		if q.err != nil {
			q.err = fmt.Errorf("qdrant 建连失败: %w", q.err)
		}
	})
	return q.cli, q.err
}

// Close 关闭底层连接；未建连时为空操作。
func (q *Qdrant) Close() error {
	if q.cli != nil {
		return q.cli.Close()
	}
	return nil
}

var waitTrue = true

// EnsureCollection 确保 collection 存在：不存在则按 cosine + dense 创建。
func (q *Qdrant) EnsureCollection(ctx context.Context, dim int) error {
	cli, err := q.client()
	if err != nil {
		return err
	}
	exists, err := cli.CollectionExists(ctx, q.Collection)
	if err != nil {
		return fmt.Errorf("qdrant 查询 collection 失败: %w", err)
	}
	if exists {
		return nil
	}
	err = cli.CreateCollection(ctx, &qdrant.CreateCollection{
		CollectionName: q.Collection,
		VectorsConfig: qdrant.NewVectorsConfig(&qdrant.VectorParams{
			Size:     uint64(dim),
			Distance: qdrant.Distance_Cosine,
		}),
	})
	if err != nil {
		return fmt.Errorf("qdrant 创建 collection 失败: %w", err)
	}
	return nil
}

// Upsert 写入或覆盖 points（wait=true 等落盘）。
func (q *Qdrant) Upsert(ctx context.Context, points []Point) error {
	if len(points) == 0 {
		return nil
	}
	cli, err := q.client()
	if err != nil {
		return err
	}
	structs := make([]*qdrant.PointStruct, len(points))
	for i, p := range points {
		structs[i] = &qdrant.PointStruct{
			Id:      qdrant.NewID(p.ID),
			Vectors: qdrant.NewVectorsDense(p.Vector),
			Payload: qdrant.NewValueMap(p.Payload),
		}
	}
	_, err = cli.Upsert(ctx, &qdrant.UpsertPoints{
		CollectionName: q.Collection,
		Wait:           &waitTrue,
		Points:         structs,
	})
	if err != nil {
		return fmt.Errorf("qdrant upsert 失败: %w", err)
	}
	return nil
}

// DeleteByIDs 按 point id 批量删除。
func (q *Qdrant) DeleteByIDs(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	cli, err := q.client()
	if err != nil {
		return err
	}
	pids := make([]*qdrant.PointId, len(ids))
	for i, id := range ids {
		pids[i] = qdrant.NewID(id)
	}
	_, err = cli.Delete(ctx, &qdrant.DeletePoints{
		CollectionName: q.Collection,
		Wait:           &waitTrue,
		Points:         qdrant.NewPointsSelectorIDs(pids),
	})
	if err != nil {
		return fmt.Errorf("qdrant 按 id 删除失败: %w", err)
	}
	return nil
}

// docIDFilter 按 payload doc_id 匹配（删除与 scroll 共用）。
func docIDFilter(docID string) *qdrant.Filter {
	return &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch("doc_id", docID)}}
}

// DeleteByDocID 按 payload doc_id 删除该文档全部 points。
func (q *Qdrant) DeleteByDocID(ctx context.Context, docID string) error {
	cli, err := q.client()
	if err != nil {
		return err
	}
	_, err = cli.Delete(ctx, &qdrant.DeletePoints{
		CollectionName: q.Collection,
		Wait:           &waitTrue,
		Points:         qdrant.NewPointsSelectorFilter(docIDFilter(docID)),
	})
	if err != nil {
		return fmt.Errorf("qdrant 按 doc_id 删除失败: %w", err)
	}
	return nil
}

// docIDsFilter 按一批 doc_id 匹配（MatchAny 任一命中）。
func docIDsFilter(docIDs []string) *qdrant.Filter {
	return &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatchKeywords("doc_id", docIDs...)}}
}

// SetPayloadByDocIDs 原地更新一批文档全部 points 的 kb_id（不动向量与 point id），
// 供文档跨库迁移使用；每批最多 100 个 doc_id 避免过滤条件过大。
func (q *Qdrant) SetPayloadByDocIDs(ctx context.Context, docIDs []string, kbID string) error {
	if len(docIDs) == 0 {
		return nil
	}
	cli, err := q.client()
	if err != nil {
		return err
	}
	payload := qdrant.NewValueMap(map[string]any{"kb_id": kbID})
	const batchSize = 100
	for start := 0; start < len(docIDs); start += batchSize {
		end := start + batchSize
		if end > len(docIDs) {
			end = len(docIDs)
		}
		if _, err := cli.SetPayload(ctx, &qdrant.SetPayloadPoints{
			CollectionName: q.Collection,
			Wait:           &waitTrue,
			Payload:        payload,
			PointsSelector: qdrant.NewPointsSelectorFilter(docIDsFilter(docIDs[start:end])),
		}); err != nil {
			return fmt.Errorf("qdrant 按 doc_id 更新 kb_id 失败: %w", err)
		}
	}
	return nil
}

// ScrollDocChunkIDs 列出某文档在向量库中的全部 point id（对账用）。
// point id 与 p_doc_chunks.chunk_id 同为标准 uuid 文本，不经归一。
func (q *Qdrant) ScrollDocChunkIDs(ctx context.Context, docID string) ([]string, error) {
	cli, err := q.client()
	if err != nil {
		return nil, err
	}
	limit := uint32(10000)
	points, err := cli.Scroll(ctx, &qdrant.ScrollPoints{
		CollectionName: q.Collection,
		Filter:         docIDFilter(docID),
		Limit:          &limit,
		WithPayload:    qdrant.NewWithPayload(false),
		WithVectors:    qdrant.NewWithVectors(false),
	})
	if err != nil {
		return nil, fmt.Errorf("qdrant scroll 失败: %w", err)
	}
	ids := make([]string, len(points))
	for i, p := range points {
		ids[i] = p.Id.GetUuid()
	}
	return ids, nil
}

// ScoredPoint 向量检索命中：point id（标准 uuid 文本）与相似度得分（cosine）。
type ScoredPoint struct {
	ID    string
	Score float32
}

// Search dense 向量检索：query 向量 + kb_id MatchAny 过滤，按得分降序返回至多 topN 条。
// kbIDs 为空或 topN 为 0 时直接返回空（无权限范围即无结果，不发起请求）。
func (q *Qdrant) Search(ctx context.Context, vector []float32, kbIDs []string, topN uint64) ([]ScoredPoint, error) {
	if len(kbIDs) == 0 || topN == 0 || len(vector) == 0 {
		return nil, nil
	}
	cli, err := q.client()
	if err != nil {
		return nil, err
	}
	points, err := cli.Query(ctx, &qdrant.QueryPoints{
		CollectionName: q.Collection,
		Query:          qdrant.NewQueryDense(vector),
		Filter:         kbFilter(kbIDs),
		Limit:          &topN,
		WithPayload:    qdrant.NewWithPayload(false),
	})
	if err != nil {
		return nil, fmt.Errorf("qdrant 向量检索失败: %w", err)
	}
	out := make([]ScoredPoint, len(points))
	for i, p := range points {
		out[i] = ScoredPoint{ID: p.Id.GetUuid(), Score: p.Score}
	}
	return out, nil
}
