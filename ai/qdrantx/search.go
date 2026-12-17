package qdrantx

import (
	"github.com/qdrant/go-client/qdrant"
)

// kbFilter 构造 kb_id MatchAny 过滤：payload 中 kb_id 命中任一可访问库即召回。
// 权限集合由调用方（server_kb 权限解析）算好后传入，本包不做权限判断。
func kbFilter(kbIDs []string) *qdrant.Filter {
	return &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatchKeywords("kb_id", kbIDs...)}}
}
