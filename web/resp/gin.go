// gin 写入辅助：把本包的响应结构直接落到 gin.Context，HTTP 状态取 Code。
//
// 为什么放在框架而不是各业务仓库自写一遍：Code 就是 HTTP 状态码，
// 「写 body」与「写状态」必须同源，否则业务侧会出现 body.code=200 而 HTTP=500
// 这类两套口径（调用方只能靠其中一个判断成败）。
// 单独成文件而不是塞进 resp.go：resp.go 保持零依赖（纯结构 + 构造），
// 只有需要 gin 的项目引入本文件所在编译单元，非 HTTP 场景不受牵连。
package resp

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// Write 按 r.Code 同时写 HTTP 状态与 body（成功与失败都走这一个出口）。
func Write[T any](c *gin.Context, r Resp[T]) {
	status := r.Code
	if status == 0 {
		// Code 未显式赋值时不得输出 0 状态
		status = http.StatusOK
	}
	c.JSON(status, r)
}

// OK 输出成功响应（HTTP 200 + data）。
func OK[T any](c *gin.Context, data T) {
	Write(c, Success(data))
}

// NoData 输出成功但无数据体的响应。
func NoData(c *gin.Context) {
	Write(c, SuccessNoData())
}

// BadRequest 400：入参缺失或非法。
func BadRequest(c *gin.Context, msg string) {
	Write(c, Fail(http.StatusBadRequest, msg))
}

// Unauthorized 401：未认证或会话失效。
func Unauthorized(c *gin.Context, msg string) {
	Write(c, Fail(http.StatusUnauthorized, msg))
}

// Forbidden 403：已认证但无权（权限判定与数据范围判定都用它）。
func Forbidden(c *gin.Context, msg string) {
	Write(c, Fail(http.StatusForbidden, msg))
}

// NotFound 404：资源不存在，或按「不泄露存在性」口径把无权访问也报 404。
func NotFound(c *gin.Context, msg string) {
	Write(c, Fail(http.StatusNotFound, msg))
}

// Conflict 409：与现有状态冲突（重名、并发修改等）。
func Conflict(c *gin.Context, msg string) {
	Write(c, Fail(http.StatusConflict, msg))
}

// TooLarge 413：超出体积/配额上限。
func TooLarge(c *gin.Context, msg string) {
	Write(c, Fail(http.StatusRequestEntityTooLarge, msg))
}

// TooManyRequests 429：限流。
func TooManyRequests(c *gin.Context, msg string) {
	Write(c, Fail(http.StatusTooManyRequests, msg))
}

// BadGateway 502：上游依赖（模型服务/转换服务/第三方认证）失败，与自身 500 区分开，
// 调用方据此决定是重试上游还是排查本服务。
func BadGateway(c *gin.Context, msg string) {
	Write(c, Fail(http.StatusBadGateway, msg))
}

// InternalError 500：固定安全文案，绝不下发内部错误细节。
func InternalError(c *gin.Context) {
	Write(c, Fail(http.StatusInternalServerError, "服务暂时不可用"))
}
