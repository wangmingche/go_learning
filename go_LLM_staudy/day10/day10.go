/*Day 10 
Agent 进阶，规划agent，子agent，Self-Agent 反思，Agent 评估， Redis 会话存储
适配：Go 后端A AI应用/大院私有化场景，工程落地向
产出： 会话持久化方案，任务拆解规划器，反思校验流程
重点：会话历史裁剪，摘要归档，子agent 隔离，Agent 评估集构建

一， 核心概念梳理；

	1. 普通的 Tool Agent VS 规划agent （Plan Agent）

	简单 Tool Agent VS （day09): 一问一循环，单次思考后哦直接调用工具；适合短任务，确定性查询（查知识库，查时间）。
	   没有全局视觉，容易反复绕路，重复调用工具。
	规划Agent：先做任务拆解 （Task Planning),生成子任务清单，依赖顺序，在分步执行；执行一段后校验进度，动态修改计划
	适合复杂任务：比如 "根据多份文档写一份总结报告"，多步骤数据分析

	规划范式：
	用户需求--》规划器LLM生成Plan（子任务列表+ 依赖）--》逐个执行子任务（可派发给子 Agent）--》进度校验 -》self-Reflect 反思：
	是否偏离目标，是否需要重新规划 -》全部完成后合并输出

	面试一句话区分： Tool- Agent 是边走边想；规划 Agent 是先列路线，边走边修正路线

	2. 子 Agent（sub-Agent）隔离
	子 Agent = 独立的Agent实例，拥有独立：上下文，权限集，工具白名单，最大轮次，Traceld.
	使用场景：

		1.按领域拆分：检索子Agent，SQL查询子agent， 文档解析子Agent
		2.权限隔离： 子Agent只分配L0/L1 低风险工具，父Agent 不能接触高危能力
		3. 故障隔离： 单个子Agent 死循环/报错，不能拖垮主Agent

		通信模式：父Agent 下发子任务-》子Agent 独立执行并返回结构化结果（JSOn）-》父 Agent h汇总，子Agent 之间默认不互通上下文

		坑： 不要无限嵌套 子Agent, 设置嵌套深度上限（比如最多3层），防止资源爆炸

	3. Self-Reflect 反思校验

		反思是独立一轮LLM调用，不是默认自带能力。
		反思阶段输入：原始目标+当前的执行记录+已经获取结果
		
		反思判断纬度：

		1.信息够不够？是否缺少资料，需要继续调用工具？
		2.结果是否和用户目标偏离？有没有跑题？
		3.有没有幻觉，数据矛盾？（多源结果冲突检测）
		4. 当前计划是否失效？是否要重新规划？

		两种落地模式：

		** 轻量：每完成一个子任务触发一次反思
		** 重量级： 全部跑完子任务后统一复盘，修正答案
		** 工程注意： 反思回额外消耗Token，生产要做开关；简单查询任务直接关闭反思，控制成本
    4. 会话存储：redis  持久化会话（重点，承接上下文超限）

		内存会话只适合单机demo; 多实例 部署必须外部啊存储 Redis
		存储设计：

		** key: agent: session:{seesionId}.
		** value: Json 完整消息列表 {message} + meta(useid,plan,roound, 创建时间，过期时间)
		** 过期策略； TTL，比如24H 自动气你闲置会话，避免redis 膨胀

		** 大窗口处理方案三选一（可组合）

			1. 截断：从最古老的消息丢弃（粗暴，容易丢前置关键指令）
			2. 摘要归档（推荐大院场景）：把早期历史交给 LLM 压缩成一段摘要 summary，保留近期原始会话，摘要放进system 提示词
			3. 向量检索召回历史： 超限后不塞全部历史，根据当前 query 召回相关历史片段

	5. Agent 评估集构建（工程痛点）

	RAG评估看召回，准确率；Agent 评估更难，因为有动作序列
	评估数据集组成：

	** Query；复杂用户问题
	** Golden: 预期动作序列 + 预期输出
	** 评估指标：
		*** 任务成功率：是否最终完成目标
		*** 路径效率； 工具调用伦茨，越少越好 （是否冗余掉调用）
		*** 合规率； 有没有越权调用高危工具，参数非法
		*** 幻觉率： 反思阶段检测结果矛盾/虚假信息
	评估方式：人工标注 + LLM-as-judge 双检验

	面试背诵题库：

	1.规划 Agent 和普通的 Tool Agent 区别？什么时候选择规划Agent?
	  普通 Tool Agent 即时思考，即时调用工具，适合短，简单查询；规划Agent 先拆解任务，建立执行计划，可动态重规划，
	  适合多步骤，有依赖的复杂任务，比如文档分析，数据汇总。
	2. 会话上下文窗口超限有几种方案，优缺点？

		* 直接截断：实现最简单，容易丢失前置关键指令，风险高；
		* LLM摘要归档： 把久远历史压缩成摘要放入 System Prompt,效果好，额外消耗 token;
		* 向量召回历史： 只召回和当前quey 相关片段，节省窗口，缺点是会丢失对话时序信息；
		* 工程上一般摘要 + 截断组合使用
	3. 子Agent隔离怎么做？为什么要限制嵌套深度？
	 答： 每个子Agent 独立session,独立工具白名单，独立权限，独立traceid;父 Agent下发结构化任务，子Agent 返回结构化
	 Json。嵌套太深会带来 token 爆炸，链路过长，故障连锁，所以设置最大嵌套深度（一般2-3）。
	
	4. Agent 评估为什么比RAG评估更难？LLM-as-judge 有什么弊端？
	答： RAG 评估看单条召回结果；Agent 是动作序列，正确答案不唯一，路径可以多样化。LLM 裁判有主动偏差，容易放水，多以
	最好搭配人工抽样复核，硬规则校验（权限，轮次，禁止高危动作） 一起评估

	5. Self-Reflect 反思放在哪个时机？反思一定会开启么？
	答： 可以放在每个子任务结束，或者全部任务跑完之后，反思会增加一轮LLM调用，增加成本，简单查询类场景关闭反思开关

	## 四、工程坑点清单

	1. 规划生成的子任务依赖关系写错，出现循环依赖；
	2. Redis 会话只存消息，不存 Plan、Summary，重启后规划丢失；
	3. 摘要逻辑写在每次对话，高频压缩浪费 token；建议达到消息阈值才触发；
	4. 子 Agent 返回自由文本，父 Agent 很难解析，强制子 Agent 输出 JSON 结构化结果；
	5. 评估集只看最终答案对错，没有校验**动作序列是否合规**（比如有没有越权调用）。

*/

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"time"

	"github.com/redis/go-redis/v9"
)

// Task 规划子任务
type Task struct {
	TaskId  string `json:"task_id"`
	Desc    string `json:"desc"`
	Depend  []string `json:"depend"` // 依赖哪些前置任务
	Done    bool `json:"done"`
}

// AgentPlan 规划Agent的计划
type AgentPlan struct {
	Tasks []Task `json:"tasks"`
}

// SessionMeta 会话元信息，存入Redis
type SessionMeta struct {
	TraceID    string                 `json:"trace_id"`
	UserID     string                 `json:"user_id"`
	SessionID  string                 `json:"session_id"`
	MaxRound   int                    `json:"max_round"`
	MaxNest    int                    `json:"max_nest"` // 子Agent最大嵌套深度
	Messages   []map[string]any       `json:"messages"`
	Summary    string                 `json:"summary"` // 历史摘要
	Plan       *AgentPlan             `json:"plan,omitempty"`
	UpdateAt   time.Time              `json:"update_at"`
}

var rdb *redis.Client

// InitRedis 初始化会话存储
func InitRedis() {
	rdb = redis.NewClient(&redis.Options{
		Addr: "127.0.0.1:6379",
		DB:   0,
	})
}

// SaveSession 保存会话到Redis，TTL 24h
func SaveSession(ctx context.Context, sess *SessionMeta) error {
	sess.UpdateAt = time.Now()
	buf, err := json.Marshal(sess)
	if err != nil {
		return err
	}
	key := fmt.Sprintf("agent:session:%s", sess.SessionID)
	return rdb.Set(ctx, key, buf, 24*time.Hour).Err()
}

// LoadSession 加载会话
func LoadSession(ctx context.Context, sessionId string) (*SessionMeta, error) {
	key := fmt.Sprintf("agent:session:%s", sessionId)
	val, err := rdb.Get(ctx, key).Result()
	if err != nil {
		return nil, err
	}
	var sess SessionMeta
	err = json.Unmarshal([]byte(val), &sess)
	return &sess, err
}

// SummarizeHistory 摘要压缩历史（简化版，真实调用LLM）
func SummarizeHistory(ctx context.Context, msg []map[string]any) (string, error) {
	// 真实实现：把早期messages丢给LLM，生成精简摘要
	return "【历史摘要】用户询问文档相关信息，已执行检索2次", nil
}

// Planning 规划器：输入需求，输出任务计划
func Planning(ctx context.Context, userQuery string) (*AgentPlan, error) {
	// 这里调用LLM，输出结构化Task列表
	plan := &AgentPlan{
		Tasks: []Task{
			{TaskId:"t1", Desc:"检索相关文档", Depend:[]string{}, Done:false},
			{TaskId:"t2", Desc:"提取文档关键数据", Depend:[]string{"t1"}, Done:false},
			{TaskId:"t3", Desc:"生成总结", Depend:[]string{"t2"}, Done:false},
		},
	}
	return plan, nil
}

// SelfReflect 反思函数
func SelfReflect(ctx context.Context, goal string, taskResult string) (needRePlan bool, comment string, err error) {
	// LLM判断：是否信息不足、是否偏离目标
	return false, "当前结果满足需求，无需重新规划", nil
}

func main() {
	ctx := context.Background()
	InitRedis()

	// 1. 创建会话
	sess := &SessionMeta{
		TraceID:   "trace-p001",
		UserID:    "u-1001",
		SessionID: "sess-001",
		MaxRound:  12,
		MaxNest:   3,
		Messages: []map[string]any{
			{"role":"user", "content":"根据几份医疗文档生成分析报告"},
		},
	}
	_ = SaveSession(ctx, sess)

	// 2. 生成规划
	plan, err := Planning(ctx, "根据几份医疗文档生成分析报告")
	if err != nil {
		log.Fatal(err)
	}
	sess.Plan = plan

	// 3. 遍历子任务，派发子Agent执行（省略子Agent调用代码，复用Day09 RunAgent）
	for i := range plan.Tasks {
		task := &plan.Tasks[i]
		if task.Done {
			continue
		}
		log.Printf("执行子任务：%s", task.Desc)
		// 【派发子Agent】subSess := NewSubAgent(...) RunAgent(subSess)

		// 4. 反思校验
		needRePlan, reflectMsg, _ := SelfReflect(ctx, sess.Messages[0]["content"].(string), "子任务结果...")
		log.Printf("反思结果：%s，是否重规划：%v", reflectMsg, needRePlan)
		if needRePlan {
			plan, _ = Planning(ctx, sess.Messages[0]["content"].(string))
		}
		task.Done = true
	}

	// 示例：消息过多时做摘要
	if len(sess.Messages) > 18 {
		summary, _ := SummarizeHistory(ctx, sess.Messages)
		sess.Summary = summary
		// 截断旧消息，保留最近N条
		sess.Messages = sess.Messages[10:]
	}
	_ = SaveSession(ctx, sess)
	log.Println("规划Agent执行完成")
}
