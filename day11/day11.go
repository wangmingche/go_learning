//
// Author: wangmingche wangmingche@example.com
// Date: 2026-12-04 09:31:59
// LastEditors: wangmingche wangmingche@example.com
// LastEditTime: 2026-12-04 11:15:50
// Description:
//

package main

import (
	"context"
	"time"
)

/*
 Day11 | Agent 可观测，指标监控，告警，压测

 定位： 上线交付前工程保障，合规审计+稳定性+性能验证，面试高频；打磨星星观测难点，私有化告警，压测风险

 学习产出：

 1. Agent 全链路埋点规范（调用LLM，工具调用，子Agent,重试，熔断）
 2. 指标，日志，链路（OTel) 分层设计方案
 3. 告警规则模板（延迟，错误率，Token成本，异常提示注入）
 4. 压测方案 + 风险预案（私有化，限流，配额，涉密数据隔离）

重点清单：

	1.Agent 可观测分层（Metrics /Log / Trace)

		** Trace(链路追踪 Otel)
			一条用户请求完整链路： 用户提问--》路由分发--》规划Agent-->工具调用（DB/接口）--》LLM流式返回--》结果摘要
			要打上span: agent_id,session_id,轮次编号，tool_name,模型名称，是否触发反思，是否命中缓存

		** Metrics 指标（大盘看板核心）

			指标分类 |	指标示例|说明|
			流量	|请求 QPS、并发会话数、Agent 启动数量|	评估负载|
			延迟	端到端 RT、LLM 首 token 延迟、工具调用耗时、RAG 检索耗时	流式场景重点看 TTFT、token/s
			错误	4xx/5xx 错误率、LLM 超时、工具调用失败、解析 JSON 失败、权限拒绝	稳定性
			成本	输入 token 总量、输出 token 总量、单请求平均 token	预算管控、大院经费审计
			业务指标	幻觉上报数、提示注入拦截次数、拒绝回答次数、人工复核标记	安全 & 质量

		** 日志规范（审计留痕）
			日志必须可追溯： traceId,sessionId,role,prompt,model, tool参数，返回摘要，风险标签
			涉密注意: 原始用户敏感内容不能直接打印明文日志，做脱敏，摘要记录，日志留存周期等要求

	2.告警设计（适合内网私有化）

		告警不要风暴，分级：P0 阻断故障， P1性能恶化， P2 业务风险

		** p0: 服务宕机，LLM 网关不可用，核心工具（知识库检索）完成不可用
		** P1: TTFT 持续升高，错误率》阈值，token 消耗突增
		** p2: 提示注入拦截量激增，高频幻觉上报，大量长会话超限裁剪

		告警渠道： 内网短信，平台消息，运维看板（一版不允许公网邮件/企业微信外网推送）

	3. Agent 压测（重点，难点）

		普通接口压测 ≠ Agent 压测：Agent 多轮，依赖外部LLM，知识库，工具，资源联动复杂。

		压测目标：
			* 稳定并发上线；
			* 首token 延迟分布；
			* Token 消耗增速
			* 熔断，限流，降级是否生效；
			* 会话存储（redis)压力

		压测方式：
			1）基线单轮：简单提问，测基础吞吐量
			2）多轮会话压测：保留上下文，模拟真实Agent 对话
			3）异常压测：超长pormpt,恶意提示注入，工具返回异常数据

		风险控制（大院必看）
			** 压测前隔离测试模型 /测试知识库，严禁压测生产正式大模型，避免高额token消耗，知识库被脏数据污染
			** 配置压测配额上限，熔断保护，压测开关
			** 压测后输出报告： 并发--延迟曲线，错误分布，资源占用（CPU / 内存 / Redis）

    4. 配套功能能力

		** 限流：区分普通用户/内部管理员；区分LLM调用配额，工具调用配额
		** 降级：LLM慢的时候切小模型，关闭反思Self-Reflect,关闭复杂工具，优先保障基础问答可用
		** 审计导出： 支持按traceId 导出完整会话流程，用于时候排查，安全复盘

	面试题库：

		1. Agent 和普通 HTTP 接口在可观测最大的差别是什么？
			Agent 是多轮闭环，一条业务请求会多次调用LLM/工具；
			延迟不是单次 RT，存在 TTFT，多轮累加延迟；
			还要监控业务质量（幻觉，注入）而不只是技术错误
		2，流式 SSE 场景怎么统计延迟
			重点看 TTFT（首token时间），token 输出速率，不能只看整体请求结束时间。
		3， 私有化大院里日志审计又哪些特使约束？
		脱敏，留存时长，禁止外发，脱敏内容不能明文落地，操作人留痕
		4. Agent 压测要注意哪些坑？
		模型token 成本爆炸，知识库藏写，Redis会话打爆，压测流量触发安全警告，必须隔离环境+配额保护
		5. token 指标 怎么统计，放在哪一层？
			优先在LLM网关层统计，也可以在业务层接受返回 usage上报；用于计费，预算告警。
	
		坑点清单：

		不要把每一轮tool call 都新建一条独立 trace,链路会乱，排查困难
		流式返回场景，后端异常不容易被客户端感知，要埋点捕获中途断开
		提示注入拦截属于业务安全指标，要单独大盘，不能混在普通的4xx里面
		压测脚本要模拟真实会话，不能每次请求都是独立无上下文请求，结果失真

		





*/

// Agent 一轮执行埋点示意
func RunAgent(ctx context.Context,req AgentRequest)(resp AgentResp,err error){

	span := trace.SpanFromContext(ctx)
	span.SetAttributes(
		attribute.String("agent.session_id",req.SessionID),
		attribute.String("agent.tool",req.ToolName),
	)

	start := time.Now()

	defer func(){
		// 指标上报
		agentDuration.Record(ctx,time.Since(start).Microseconds(),
			metric.WithAttributes(attribute.Bool("success",err ==nil)))
		if err != nil{
			angentErrorCount.Add(ctx,1)
		}
	}

	return 
}
