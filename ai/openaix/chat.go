// Package openaix 封装 OpenAI 兼容模型服务（responses / embeddings）的官方 SDK 客户端。
// BaseURL 约定含 /v1（如 http://host:8000/v1），与模型配置页存储格式一致。
// 对话走 Responses API（/v1/responses），要求服务端支持该接口（官方 OpenAI 或兼容网关）。
package openaix

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/openai/openai-go/v3"
	"github.com/openai/openai-go/v3/option"
	"github.com/openai/openai-go/v3/packages/ssestream"
	"github.com/openai/openai-go/v3/responses"
)

// defaultHTTPClient 包级默认：120s 超时覆盖长补全；调用方可经 HC 字段覆盖。
var defaultHTTPClient = &http.Client{Timeout: 120 * time.Second}

// Chat OpenAI Responses 对话客户端。
type Chat struct {
	BaseURL string
	APIKey  string         // 为空则不发送 Authorization（内网免鉴权服务）
	Model   string
	Params  map[string]any // 附加参数（temperature 等）并入请求体；model/input/instructions 键忽略；同名键覆盖 SDK 字段
	HC      *http.Client
}

// client 按当前字段构造 SDK 客户端；显式传空 APIKey 以屏蔽 OPENAI_API_KEY 环境变量回退。
func (c *Chat) client() openai.Client {
	hc := c.HC
	if hc == nil {
		hc = defaultHTTPClient
	}
	return openai.NewClient(
		option.WithBaseURL(c.BaseURL),
		option.WithAPIKey(c.APIKey),
		option.WithHTTPClient(hc),
	)
}

// params 组装 Responses 请求；system 走 instructions，user 走 input；
// Params 中 model/input/instructions 为协议保留键，忽略以防破坏请求结构。
func (c *Chat) params(system, user string) responses.ResponseNewParams {
	p := responses.ResponseNewParams{
		Model: c.Model,
		Input: responses.ResponseNewParamsInputUnion{OfString: openai.String(user)},
	}
	if system != "" {
		p.Instructions = openai.String(system)
	}
	if len(c.Params) > 0 {
		extra := make(map[string]any, len(c.Params))
		for k, v := range c.Params {
			if k == "model" || k == "input" || k == "instructions" {
				continue
			}
			extra[k] = v
		}
		if len(extra) > 0 {
			p.SetExtraFields(extra) // 同键覆盖 SDK 字段，不产生重复键（SDK 源码语义）
		}
	}
	return p
}

// Complete 单轮对话补全，返回拼接后的输出文本。
func (c *Chat) Complete(ctx context.Context, system, user string) (string, error) {
	cli := c.client()
	resp, err := cli.Responses.New(ctx, c.params(system, user))
	if err != nil {
		return "", err
	}
	text := resp.OutputText()
	if text == "" {
		return "", fmt.Errorf("LLM 返回空文本（status=%s）", resp.Status)
	}
	return text, nil
}

// CompleteStream 流式补全（mcp_kb 问答预留）。
// SDK 的 NewStreaming 不直接返回 error，错误经 Stream.Err 延迟暴露。
func (c *Chat) CompleteStream(ctx context.Context, system, user string) *Stream {
	cli := c.client()
	return &Stream{s: cli.Responses.NewStreaming(ctx, c.params(system, user))}
}

// Stream 流式迭代器：for s.Next() { s.Text() }；结束查 s.Err()；用完 s.Close()。
type Stream struct {
	s *ssestream.Stream[responses.ResponseStreamEventUnion]
}

// Next 前进到下一个事件；非文本增量事件自动跳过。
func (s *Stream) Next() bool {
	for s.s.Next() {
		if s.s.Current().Type == "response.output_text.delta" {
			return true
		}
	}
	return false
}

// Text 当前事件的增量文本（仅 response.output_text.delta 事件有效）。
func (s *Stream) Text() string { return s.s.Current().Delta }

// Err 流式读取错误（含建流失败）。
func (s *Stream) Err() error { return s.s.Err() }

// Close 释放底层连接。
func (s *Stream) Close() error { return s.s.Close() }
