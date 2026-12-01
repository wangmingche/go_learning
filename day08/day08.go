//
// Author: wangmingche wangmingche@example.com
// Date: 2026-11-26 09:12:53
// LastEditors: wangmingche wangmingche@example.com
// LastEditTime: 2026-11-30 16:23:45
// Description:
//

package main

import "context"

/*
 RAG工程化：向量库选型，部署，索引构建，运维监控
 本日目标：
 1，主流向量库对比，能说清什么时候选哪个(尤其私有化，国产化)
 2，向量索引原理：FLAT/IVF/HNSW使用场景，参数调优，召回精度&速度取舍
 4，向量库运维：资源占用，内存/磁盘模式，备份，扩缩容，监控指标
 5，封装GO 层统一向量检索接口，屏蔽底层向量库差异（适配切换 Milvus/Chroma/Qdrant)
 6,私有化大院额外约束；外网隔离，数据不出库，审计日志，权限隔离

	 一，向量数据库选型对比
		Milvus : 成熟，分布式，支持 HNSW/IVF，国产生态好，支持RBAC，审计， 部署重，资源开销大 ，   大院私有化，海量文档（百万+），多租户，生产长期运维
		Qdrant: 性能强，轻量，支持Payload 过滤，RRF原生友好，单节点简单，   国内案例少于Milvus,国产化适配弱一点    中小规模，混合检索（向量 + 条件过滤），快速上线
		Chroma : 最简，开发调试友好，开箱即用 ， 不适合高并发，大数据量，生产稳定性一般， 本地开发，测试环境，Demo 验证，严禁大院生产
		FAISS： 检索速度天花板，纯C++库，      无原生持久化，没有权限，没有分布式，运维难，    自建服务，离线批量召回，封装一层GO RPC使用
		PGVector(Postgres 插件)  数据和业务同库，事务强一致，无需额外组件     向量规模大后性能衰减明显  中小知识库，业务数据知识库强关联，不想多维护中间件

		大院选型结论：优先 Milvus；数据量小、不想增加运维组件选 PGVector；本地开发用 Chroma。
		❌ 避坑：涉密场景不能用托管向量库（Pinecone、Weaviate 云版），必须**离线私有化部署**
	二，索引类型原理 & 参数取舍

		1.FLAT（暴力检索）
		** 原理： 和全量向量逐一算距离，不建立索引
		** 优点： 100%召回率，无参数调优
		** 缺点： 数据量大极慢
		** 适用： 小数据级（几千以内），验证Embedding 效果

		2. IVF(倒排聚类索引)
		** 原理： 先聚类成n个桶，检索只查相近桶
		** 参数： nlist 聚类中心数量，nprobe 检索多少个桶
		** 特点： 速度块，召回随nprobe 变大提升；存在漏召风险

		3. HNSW （层次导航小世界，工业界主流）

		** 原理： 多层有向图，分层跳表式快速近邻搜索
		** 核心参数：
		 	* M: 每层每个借点最大连接边（16-64），M越大精度越高， 内存越高
			* ef_construction: 建图阶段邻居侯选数越大，越大索引越慢，图质量越好
			* ef_search: 检索阶段候选数，越大召回越高，QPS越低
		** 特点：综合最有，绝大数RAG生产用HNSW；不支持原地删除，删除是标记删除，会有碎片
		面试题： HNSW 为什么删除性能差？
		答： HNSW 是图结构，删除借点需要重连邻居边，开销极大，主流实现只做软删除(标记 deleted,检索过滤)，定期重建索引清理碎片

		三， 索引构建，增量更新，删除（工程痛点）
		1。全量构建：离线跑脚本，切片--》向量化--》批量导入--》创建索引；适合冷启动
		2，增量入库：
			** HNSW 支持追加写入，但是新增数据多了之后图质量会下降，召回慢慢变差
			** 方案：双索引轮换（A索引对外服务，后台构建B新索引，构建完成原子切换 alias),零停机重建
		3， 删除 /修改
			** 软删除：payload 带is_deleted字段。检索后过滤；最简单，有空间膨胀
			** 定时任务： 低峰期重建索引，清理已删除向量
			** 不推荐频繁单条更新向量，RAG 尽量是追加 + 定期重建模式
		4， 过滤： 向量检索前 / 后过滤
			** 预过滤： 现按metadata（部门，文档密级，生效时间，）筛，再在子集里搜向量；适合密级权限隔离
			** 后过滤： 先召回向量，再过滤 payLoad;简单，但浪费检索算力

	四、Go 统一向量检索封装骨架（适配器模式，方便切换底层库）

        设计思想：业务代码只依赖VsctorStore接口，底层换向量库不用改上层RAG召回逻辑，单元测试可以mock

	五，私有化部署 & 运维监控（大院重点）

		部署要点：

		** Milvus 私有化：用Helm 部署 k8s 单节点/集群；离线包，镜像内网仓库
		** 资源隔离：向量库单独机器，不要和LLM服务，业务服务混布；HNSW 吃内存
		** 存储：元数据 etcd/Mysql, 向量数据对象存储（MinIo 内网版）
		** 权限： 账号RBAC，集合隔离，不同科室知识库分开集合，操作审计日志（谁查，查了什么文档ID，时间）
 
		核心监控指标（埋点到Otel，承接 Day4链路追踪）

		** 向量检索 P95/P99耗时，QPS，错误率
		** 召回命中率，平均召回SCore 分布
		** 内存宅用，磁盘增长，索引碎片率
		** 批量入库耗时，队列堆积
		* 审计：检索请求日志，文档访问日志
六面试题库：
 1. HNSW 和 IVF 的区别，各自调参思路？HNSW 的 M、ef_construction、ef_search 分别影响什么？
2. 向量库怎么做增量更新？HNSW 为什么不适合高频单条删除？你工程上怎么解决碎片？
3. PGVector 和 Milvus 怎么选？PGVector 有什么短板？
4. 什么是预过滤、后过滤？密级权限场景下你怎么设计文档可见性？
5. 向量检索召回质量变差，从哪些维度排查？（embedding 问题 / 索引碎片 / 参数 ef 太小 / 数据分布漂移）
6. 双索引 alias 切换方案，怎么做到重建索引不停服务？
7. 大院涉密场景，向量库有哪些强制约束？












*/

// Document 统一文档结构，所有向量库适配
type Document struct {
	ID        string
	Content   string
	Embedding []float32
	Metadata  map[string]any // 密级、部门、来源、时间、is_deleted
	Score     float64
}

type VectorStore interface {
	// BatchAdd 批量写入
	BatchAdd(ctx context.Context, docs []*Document) error
	// Search 向量检索，支持元数据过滤
	Search(ctx context.Context, vec []float32, topK int, filter map[string]any) ([]*Document, error)
	// DeleteByIDs 软删除
	DeleteByIDs(ctx context.Context, ids []string) error
	// Close 资源释放
	Close() error
}

// MilvusStore / QdrantStore / PGVectorStore 分别实现上面接口
