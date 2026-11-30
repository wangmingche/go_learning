# Tasks

- [x] Task 1: 搭新文档骨架并盘点现状
  - [x] SubTask 1.1: 确定最终章节结构（11 章：定位 / 现状 / 能力矩阵 / 20 周路线 / 每日打卡 / 项目 / 题库 / 简历 / 资料 / 验收 / 映射）
  - [x] SubTask 1.2: 盘点 day01–day10 已完成知识点与代码目录，形成「已完成清单」
  - [x] SubTask 1.3: 从原第一~七部分抽取可复用素材（题库、项目、资源、话术），标记去向

- [x] Task 2: 重写文档头与第 1–3 章
  - [x] SubTask 2.1: 写目标定位（AI Infra 工程师 / 云原生 K8s 平台方向 / 20 周 / 每周时间预算）
  - [x] SubTask 2.2: 写现状盘点（day01–day10 已完成、本机无 GPU 需租云卡、已有书籍与 12 周计划）
  - [x] SubTask 2.3: 写能力矩阵（8 个能力域 × JD 关键词 × 周次 × 面试追问点）
  - [x] SubTask 2.4: 吸收 `docs/学习计划/02_基础知识补强.md`，写「基础知识补强」章节（数学 / PyTorch / GPU 与性能 / 训练基础 / 坑清单 / 5 题自测）

- [x] Task 3: 编写 20 周五阶段路线（核心）
  - [x] SubTask 3.1: S1 W1–W4：基础补强（W1 前数学 3h、W1 PyTorch 4h、W4 前 GPU/性能 2h）+ Linux/容器/网络/K8s 核心 + Go 服务上线，含 AI 应用压缩复习安排
  - [x] SubTask 3.2: S2 W5–W8：Scheduler/Controller/Informer/kubebuilder Operator/多租户/Helm/GitOps/IaC
  - [x] SubTask 3.3: S3 W9–W12：GPU 基础/Device Plugin/GPU Operator/MIG-MPS-time-slicing/拓扑感知/Volcano-Kueue/dcgm
  - [x] SubTask 3.4: S4 W13–W16：vLLM-SGLang 部署与压测/量化/推理网关/训练任务 Operator/可观测/FinOps/SRE（W9 前补训练基础：混合精度、loss scaling、梯度累积）
  - [x] SubTask 3.5: S5 W17–W20：题库背诵/系统设计默写/项目打磨/简历/模拟面试
  - [x] SubTask 3.6: 每周统一给出「阅读章节 / 动手任务 / 交付物 / 验收标准」四要素

- [x] Task 4: 编写每日打卡 W1–W20
  - [x] SubTask 4.1: 按 20 周×7 天拆分可执行任务，避免与已完成 day01–day10 重复
  - [x] SubTask 4.2: 标记已完成项（day01–day10 对应内容）与需要租云 GPU 的天数

- [x] Task 5: 设计三个简历级实战项目
  - [x] SubTask 5.1: 项目 A：K8s GPU 任务调度与自动回收平台（GPUJob Operator）
  - [x] SubTask 5.2: 项目 B：LLM 推理服务平台（vLLM + Go 网关 + HPA/KEDA + 监控）
  - [x] SubTask 5.3: 项目 C：AI 研发云自助交付（Terraform + ArgoCD + 配额/成本看板）
  - [x] SubTask 5.4: 每个项目补「验收指标 + 可复现要求 + 简历一句话」

- [x] Task 6: 扩充面试题库并保留原题库
  - [x] SubTask 6.1: 原 14 道 Infra 题原样保留并归类
  - [x] SubTask 6.2: 新增不少于 16 道，覆盖 Linux、K8s 原理、调度/Operator、GPU/显存、推理引擎、平台设计、SRE
  - [x] SubTask 6.3: 每题给出要点式参考答案与所属阶段标签

- [x] Task 7: 写简历话术、资料、验收与映射表
  - [x] SubTask 7.1: 技能栏 / 项目栏 / 自我介绍三段，以 Infra 为主线、应用为组合叙事
  - [x] SubTask 7.2: 学习资料清单（K8s 源码、kubebuilder、Volcano/Kueue、DCGM、vLLM、Terraform 等）
  - [x] SubTask 7.3: 面试就绪验收标准（自测分、交付物数量、项目可复现）
  - [x] SubTask 7.4: 新旧内容映射表（保留/压缩/归档/删除及去向）
  - [x] SubTask 7.5: 与 `docs/学习计划/` 四份文档的映射表（00 能力自检 / 01 12 周计划 / 02 基础补强 / 03 硬件资料），声明根文件为唯一主计划、`docs/` 只读

- [x] Task 8: 压缩整合 AI 应用内容为前置基础
  - [x] SubTask 8.1: 将原 6 周路线压缩为 2–3 周复习要点（SSE/治理/会话/Prompt 安全）
  - [x] SubTask 8.2: RAG/Agent 题库保留精华题并注明「面试可加分、非 Infra 主线」
  - [x] SubTask 8.3: 链接 day01–day10 代码目录作为已完成的实证

- [x] Task 9: 全文一致性校验
  - [x] SubTask 9.1: 校验周数连续（W1–W20）、阶段覆盖、章节交叉引用正确
  - [x] SubTask 9.2: 校验打卡项与路线任务一一对应、已完成标记与 day 目录一致
  - [x] SubTask 9.3: 校验 Mermaid/表格语法与目录锚点可用
  - [x] SubTask 9.4: git diff 自查（仅 `学习清单.md` 变更，未提交，等待用户确认）

# Task Dependencies
- Task 2 依赖 Task 1（需要现状盘点与素材清单）
- Task 3 依赖 Task 2（能力矩阵决定每周重点）
- Task 4 依赖 Task 3（打卡由周任务拆分）
- Task 5 可与 Task 6 并行
- Task 7 依赖 Task 5、Task 6（话术与验收需要项目与题库定稿）
- Task 8 可与 Task 3 并行（内容素材独立）
- Task 9 依赖全部前置任务完成
