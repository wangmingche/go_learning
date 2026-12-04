# DeepInfer 架构分析

> 分析对象：本仓库本地快照（`README.md` 标注为 2026.11.28 版本特性）
> 分析方式：静态代码走查 + 官方部署 Q&A（`doc/inference_deployment_qa.md`）交叉印证
> 代码引用约定：路径均相对仓库根目录，`文件 → 类.方法` 形式便于 IDE 跳转
> 说明：本仓库的开源范围是 DeepInfer 的推理引擎与内核，**分布式 KV Cache 存储、P/D/VE 各阶段的负载均衡组件未开源**，本文只覆盖仓库内可见部分

---

## 1. 一套框架解决什么问题

DeepInfer 是 DeepSeek 生产环境（DeepSeek-V4.1-Flash）的推理框架开源版，当前只支持这一个模型、以**离线推理**为主。它的核心命题不是"能跑起来"，而是在集群规模下同时拿到**高吞吐**和**低延迟**，具体拆成三条设计目标（见 `doc/inference_deployment_qa.md` 开篇）：

1. **多厂商加速器**：同一套代码跑通 NVIDIA SM100 GPU 与华为 Ascend 950 NPU，并且两边都吃到平台特性。
2. **按阶段组织算力**：Prefill 用普通 8 卡机、Decode 用 64–128 卡超节点，计算/通信/调度围绕两阶段截然不同的负载特征设计。
3. **KV Cache 保留 72 小时以上**：用超长缓存窗口换掉重复 prefill，把"缓存命中"变成第一等性能手段。

由此衍生出本仓库最值得学习的几个设计：

- 调度与模型执行**解耦到两个语言层**：调度、元数据、采样簿记在 C++（`csrc/engine`），模型与并行策略在 Python（`deepinfer/model_executor`）。
- **异步（zero-overhead）调度**：CPU 侧调度与 GPU 侧执行重叠，把"一个 step 内串行做完所有事"变成流水线。
- **Wide-EP + EPLB**：Decode 阶段把专家并行开到 64–128，再用专家负载均衡抵消不均衡。
- **双栈内核路由**：同一份 TileLang 算子接口，按平台自动加载 `cuda/` 或 `asc/` 实现。

一句话概括：**DeepInfer 是一个"Python 写策略、C++ 管数据面、TileLang 写内核、按平台自动换实现"的推理框架。**

---

## 2. 分层架构全景

```mermaid
flowchart TB
    subgraph L1["接入层 entrypoints/"]
        A1["LLM 门面<br/>entrypoints/llm.py"]
        A2["EngineArgs 配置<br/>engine/arg_utils.py"]
    end

    subgraph L2["引擎层 engine/（Python 控制面 + C++ 数据面）"]
        B1["LLMEngine.step<br/>engine/llm_engine.py"]
        B2["Scheduler<br/>csrc/engine/scheduler.hpp"]
        B3["BlockManager / Allocator<br/>csrc/engine/block_manager.hpp<br/>csrc/engine/block_allocator.cpp"]
        B4["输入元数据<br/>csrc/engine/input_metadata/"]
    end

    subgraph L3["执行层 worker/"]
        C1["Worker.execute_model_step<br/>worker/worker.py"]
        C2["ModelRunner<br/>worker/model_runner.py"]
        C3["CudaGraphRunner<br/>worker/cuda_graph_runner.py"]
        C4["CacheEngine<br/>worker/cache_engine.py"]
    end

    subgraph L4["模型层 model_executor/"]
        D1["DeepseekForCausalLM<br/>models/deepseek.py"]
        D2["V41Builder / v4_modules<br/>models/v4_modules/*"]
        D3["DFlash MTP<br/>models/mtp/dflash.py"]
        D4["并行组与通信<br/>parallel_utils/*"]
        D5["EPLB 专家均衡<br/>eplb/*"]
    end

    subgraph L5["内核层 layers/"]
        E1["Attention 后端<br/>layers/attention_backend.py"]
        E2["TileLang ops 路由<br/>tilelang_ops/ops.py"]
        E3["Linear / Sampler / RoPE<br/>layers/linear.py 等"]
    end

    subgraph L6["C++ 扩展 csrc/"]
        F1["engine pybind"]
        F2["shm_broadcast"]
        F3["copy_streams"]
        F4["graph_timer"]
        F5["eplb udma（NPU）"]
    end

    subgraph L7["硬件与内核库"]
        G1["NVIDIA: CUDA 13.2<br/>FlashMLA / DeepGEMM / DeepEP / DeepSelect"]
        G2["Ascend: CANN 9.3<br/>asc TileLang / UDMA / HCCL"]
    end

    A1 --> B1
    A2 --> B1
    B1 --> B2
    B2 --> B3
    B1 --> B4
    B1 --> C1
    C1 --> C2
    C2 --> C3
    C1 --> C4
    C2 --> D1
    D1 --> D2
    D2 --> D3
    D2 --> D4
    D2 --> D5
    D2 --> E1
    D2 --> E2
    D1 --> E3
    B3 --> F1
    B2 --> F1
    D4 --> F2
    C2 --> F3
    C2 --> F4
    D5 --> F5
    E1 --> G1
    E1 --> G2
    E2 --> G1
    E2 --> G2
```

**各层职责速览**

| 层 | 职责 | 关键入口 |
|---|---|---|
| 接入层 | 面向用户的离线 `generate()`，批量提交请求 | `entrypoints/llm.py → LLM.generate` |
| 引擎层 | 调度决策、KV block 分配、输入元数据准备、输出回写 | `engine/llm_engine.py → LLMEngine.step`；`csrc/engine/scheduler.hpp` |
| 执行层 | 单步的 forward / post-process / sample 编排，CUDA Graph、KV 内存池 | `worker/worker.py → Worker.execute_model_step` |
| 模型层 | 模型结构、并行切分、权重加载、量化、EPLB | `models/deepseek.py → DeepseekForCausalLM` |
| 内核层 | attention / GEMM / 采样等算子，按平台路由 | `layers/tilelang_ops/ops.py`、`layers/attention_backend.py` |
| C++ 扩展 | 调度与序列对象、共享内存广播、批量拷贝、图计时 | `csrc/pybind.cpp` |
| 硬件 | CUDA / CANN 双栈 | `platform.py` 决定加载哪套 |

一个容易忽略的点：`deepinfer/__init__.py` 会按 `<accelerator>-<arch>` 把 `deepinfer/_so/<tag>` 挂到 `__path__`，**同一份源码可以并存两套编译产物**，切换只靠环境变量 `DEEPINFER_ACCELERATOR`。这是双栈共存的关键实现。

---

## 3. 端到端请求生命周期

```mermaid
sequenceDiagram
    participant U as 用户
    participant L as LLM (entrypoints)
    participant E as LLMEngine
    participant S as Scheduler (C++)
    participant W as Worker
    participant M as ModelRunner / Graph
    participant P as Sampler

    U->>L: generate(prompts, SamplingParams)
    L->>L: tokenizer.encode
    L->>E: add_request(request_id, prompt_token_ids, ...)
    E->>E: 构造 pybind Sequence
    E->>S: add_sequence → waiting 队列
    loop 每个 step
        E->>S: schedule(sequence_metadata_pool)
        S-->>E: seq_metadata_list + SchedulerOutputs
        E->>E: clone / zero blocks（前缀共享时）
        E->>W: execute_model_step
        W->>M: execute_main_model（CUDA Graph replay 或 eager）
        M-->>W: model_output + input_metadata
        W->>P: execute_sample（prefill 采样 / decode 验证）
        P-->>W: SamplerOutput
        W->>S: process_outputs（ZOS 下延后一步）
        S-->>E: RequestOutput（来自 RequestOutputPool）
    end
    E-->>L: 返回输出
    L-->>U: 解码后的文本
```

### 3.1 提交与入队

- `LLM.generate`（`deepinfer/entrypoints/llm.py`）负责 tokenize、批量 `_add_request`，然后进入 `_run_engine` 循环调用 `LLMEngine.step()`。
- `LLMEngine.add_request`（`deepinfer/engine/llm_engine.py`）解析 `SamplingParams`、处理多模态 prompt 覆写，再通过 pybind 构造 C++ 的 `Sequence`（`csrc/engine/pybind_sequence.cpp` → `SequenceInit`）。
- 结构化输出（SO）的语法编译器 `so_matcher_builder` 可能异步构建，构建完成后回调入队——这也是为什么调度里会有 `so_status` 的簿记逻辑（`llm_engine.py` 中 `prompt_run` 分支对 `so_status` 的处理与 `FINISHED_SO_FAILED` 兜底）。
- `Scheduler::add_sequence`（`csrc/engine/scheduler.hpp`）把序列放进 `waiting`；多模态请求初始 `schedulable=false`，等 `fetch()` 完成后由 `set_schedulable` 放行。

### 3.2 一个 step 里发生什么

`LLMEngine.step`（`deepinfer/engine/llm_engine.py`）是全局节拍器，顺序固定：

1. `scheduler.schedule(sequence_metadata_pool)` —— 纯 C++，全程 `gil_scoped_release`；
2. `has_clone_or_zero` 时执行 `clone_and_zero_states_and_blocks_on_default_stream`（前缀共享/重算需要的块克隆与清零），并把解钉操作登记到 `deferred_release`；
3. `post_schedule` 处理 SO 状态；
4. 多模态 `fetch()` + 失败请求 abort；
5. `_execute_model_async_step` → `_run_workers("execute_model_step")`；
6. 返回 `RequestOutput`（由 `RequestOutputPool` 管理，**下一步会被自动释放**，需要跨 step 保留必须 `pool.clone`）。

### 3.3 Worker 单步编排

`Worker.execute_model_step`（`deepinfer/worker/worker.py`）的注释就把顺序写清楚了，四段式：

```
1. forward 当前步（main model）
2. post-process 上一步
3. sample 当前步
4. post-process 当前步：非 ZOS 立即做；ZOS 推迟到下一步，与 forward 重叠
```

关键细节：

- driver worker 先算 `total_q`，decode 时调 `_correct_seqlens_qk` 修正滞后的 `seqlens_q/k`（ZOS 下 GPU 侧 kernel 写回的 `seqlens_q_cpu` 要 `synchronize` 后才能用于采样元数据）。
- `pre_sampler_sync` 时统一释放前一 step 的延迟资源（`deferred_release`），这也是避免显存/对象泄漏的关键。
- 非 ZOS 路径会在 `_post_process_step` 前 `sample_end_evt.synchronize()`，避免把 GPU 执行时间算进 `worker.post_process` 的 CPU 计时。

---

## 4. 调度器设计

调度器是整个仓库最有含金量的部分，全部在 `csrc/engine/scheduler.hpp`（约 1200 行），Python 只负责触发。

### 4.1 队列与连续批处理

- 四个核心容器：`waiting`、`running`、`prompted`、`_prefill_inflight`。
- 每个 decode step 对 `running` 里的每条序列执行 `_append_slot`：输出长度增长时申请新 block，同时归还冗余块，保证 KV 增长与块占用同步。
- `running` 按 `get_output_len()` 降序后从尾部取，实际效果接近 **LCFS（后进先出）**——短输出请求更早完成，长输出请求留在批里持续吃吞吐。

### 4.2 抢占与重算

显存不够时 `_preempt`（`scheduler.hpp`）：

- `stop_preempted_request` 开启时直接终止；SO 请求同样直接结束（语法状态无法安全回滚）；
- 否则 `reset_for_recompute` 后 `push_front(waiting)`，后续重新 prefill；
- 被抢占序列的 block 会释放，若存在前缀共享则依赖引用计数与 `clone_blocks` 处理"半个块"的写竞争。

### 4.3 Chunked Prefill

- 开关与参数在 `deepinfer/engine/arg_utils.py`（`chunked_prefill`）。
- `seqlen_q` 受 `max_num_batched_tokens`、`cp_align`、`chunk_checkpoints` 共同约束；`_adjust_chunk_size` 会避免把 chunk 切在图片 token 中间（多模态场景）。
- 未切完的序列留在 `waiting`；NORMAL 引擎在分块 prefill 后会直接 `break`，把剩余预算留给 decode。

### 4.4 DP 步型投票：这一步到底做 prefill 还是 decode

Attention DP 意味着每个 rank 只是 token 副本，**所有 rank 必须做同一种 step**。NORMAL 引擎的做法：

- 每 `DEEPINFER_PREFILL_ATTEMPT_INTERVAL`（默认 70）个 decode step 尝试一次"全员都有 prompt"的集体 prefill（ALL 点）；
- 每 `DEEPINFER_PREFILL_ANY_ATTEMPT_INTERVAL`（默认 100）做一次 ANY 保底，避免孤立 rank 饿死；
- 用 `_dp_allreduce` 汇总各 rank 的决策，并受 `GPU_CACHE_PREFILL_WATERMARK = 0.9` 约束；
- 第二轮投票防止"空 prompt"导致死循环。

这是一个典型的**分布式一致性决策**：把"批处理选择"提升为全局集合通信问题。

### 4.5 异步 / zero-overhead 调度（ZOS）

开关：`DEEPINFER_ZERO_OVERHEAD_SCHEDULING`（NORMAL / COMPLETION 引擎默认开）。

调度侧：

- `_schedule_zos_prologue` 在下次 `schedule()` 前把 in-flight prefill 放回队列；
- `process_outputs` 顺延一步；
- 输入元数据用 `prepare_zos_inputs` / `prepare_decode_zos_inputs` 生成，并对滞后的 `seqlens_q/k` 做 `_correct_seqlens_qk` 修正。

执行侧：

- 上一步 `post_process` 挪到本步 forward 之后（`worker.py`），于是 **CPU 做上一批的收尾时，GPU 已经在跑当前批**；
- 释放动作集中到 `pre_sampler_sync` 的 `DeferredRelease`，避免边算边释放引发 UAF；
- 采样 kernel 通过 event 把 `seqlens_q` 写回 CPU，保证下一步调度看到的是真实值。

收益：把每步固定的 CPU 开销（调度、元数据、采样簿记）藏进 GPU 执行时间，是 decode 阶段压低 TBT 的关键手段。

### 4.6 为什么调度器写在 C++

- 每 step 都要遍历所有 running 序列做 block 增删、元数据填充，属于高频热路径；
- 全程 `py::gil_scoped_release`，可与 Python 侧线程并行；
- 与 block manager 共享同一把锁（`BlockManagerMutexAcquire` 同时锁 KV 与 state manager），避免跨语言加锁的复杂度。

---

## 5. KV Cache 与内存管理

### 5.1 block 化的 KV

- block 大小来自 `ModelMetadata.resolved_tokens_per_block`（`deepinfer/engine/arg_utils.py`），每 block 字节数由 `CacheEngine.get_cache_block_size`（`deepinfer/worker/cache_engine.py`）计算；
- 压缩 KV 层单独折算：`token_per_block = block_size // kv_compress_ratio`，即压缩层一个 block 装更多 token。

### 5.2 BlockManager 与两种分配器

`csrc/engine/block_manager.hpp`：

- `ref_counts_` 引用计数、`num_free_blocks_`、`allocate_batch` / `allocate_next` / `free` / `pin`；
- block 0 保留不分配；`can_allocate` 返回 `OK / LATER / NEVER` 三态，供调度器决定"推迟"还是"放弃"；
- `free_seq_nolock` 同时释放 `block_table` 与 `state_id`。

`csrc/engine/block_allocator.cpp`：

- `FifoBlockAllocator`（默认，`freelist`）：分配快、碎片可能多；
- `BuddyBlockAllocator`：尽量给连续块，适合大块搬运/CP 场景；
- 通过 `DEEPINFER_KV_BLOCK_ALLOCATOR` 切换；**state slot 固定用 freelist**。

### 5.3 前缀复用与 fork

本仓库**没有 block 级哈希缓存表**（这点与 vLLM 的 automatic prefix caching 不同）：

- 命中信息由外部注入：`Sequence.cached_hit_tokens` / `num_cached_tokens`，以及 `Scheduler.try_allocate_seq`；
- 真正的多请求共享靠 `fork_seq`（`scheduler.hpp`）：`branch_id` 用 `_` 前缀标记，`pin_blocks` 让父子共享前缀块；末尾可能"写了一半"的块通过 `clone_blocks` 拷贝，`clone_and_zero_states_and_blocks` 在默认流上完成清零；
- 分布式 KV 存储（72h 保留、3FS 落盘）属于**未开源组件**，代码中只留了 `copy_state` / `copy_decode_states` 这样的接口痕迹（`llm_engine.py`）。

### 5.4 SWA / state slot

- `state_manager` 管 state slot 分配；
- SWA 用 ring 布局：`slot_mapping_store_swa = state_id * swa_block_size + pos % swa_block_size`，窗口外写 -1；
- `swa_valid_start`、`StateBlock`、`GPUCacheInterface` 都在 `worker/cache_engine.py`，压缩 cache 用 `slot_mapping_store_ca[ratio]` 按压缩率分组。

### 5.5 输入元数据：把"逻辑序列"翻译成"kernel 参数"

入口是 `PrepareArgs` + `prepare_prompt_v4` / `prepare_decode_v4`（`csrc/engine/input_metadata/prepare_tensor_input_v4.cpp`）：

| 产出 | 含义 |
|---|---|
| `input_ids[total_q]` | 扁平化 token（decode 时 draft token 排在主 token 之后） |
| `context_lens[total_q]` | 每行 query 能看到的历史长度 |
| `block_tables[total_q, max_num_blocks]` | 逻辑块 → 物理块映射 |
| `slot_mapping_store_swa` / `store_ca` | KV 写入位置（SWA ring / 压缩层） |
| `cu_seqlens_q` / `cu_seqlens_k` | varlen attention 的段偏移，支持 CP mirror |
| `valid_token_mask`、`positions`、`ngram_token_ids` | MTP 验证、RoPE、Engram 所需 |

搬运层面还有一个精巧设计：`BlockLoadPlan`（`block_load_plan.cpp`）用 `[N,4]` 段描述 `(src_block_id, src_begin, src_end, dst_offset)`，`src=-1` 表示零填充，`append_ring_range` 支持环形缓冲——这样"从分布式 KV 存储拉回历史 block"和"本地拷贝"可以复用同一套批量搬运接口。

### 5.6 采样输入的准备

`prepare_sampler_inputs`（`csrc/engine/prepare_sample.cpp`）一次性打包：

- `selected_token_indices`（每请求最后一个输出行/验证行）；
- `temperatures / top_ps / top_ks / seq_seeds / sample_positions`；
- prompt logprobs 行、EOS 抑制行；
- `mtp_info_read_rows / mtp_info_write_slots / stop_token_ids`；
- MTP 相关：`mtp_first_token_positions`、`mtp_seqlens_q`、`golden_output`。

先在 pinned CPU 内存组装，再 `copy_to_device`——这也是 ZOS 能与 forward 重叠的前提（CPU 侧准备不占 GPU 时间）。

---

## 6. 模型结构与并行策略

### 6.1 V4.1-Flash 主干

```mermaid
flowchart LR
    A["MultimodalEmbedding"] --> B["MoeDecoderBlockHC x N"]
    B --> C["MainPredictHeadHC<br/>output_norm + lm_head"]
    C --> D["DFlashNextPredictHeadHC x nextn<br/>（MTP / 投机解码头）"]
    C --> E["Sampler"]

    subgraph BLK["单个 MoeDecoderBlockHC"]
        B1["attn_norm_forward<br/>HC mix + norm + FP8 cast"] --> B2["V4Attention<br/>Q/KV 投影 + Compressor + MQA index + SWA/CA"]
        B2 --> B3["ffn_norm_forward"] --> B4["DeepseekMoE<br/>TopKGate + FusedExperts + SharedExpert"]
    end
    B -.-> BLK
```

- 组装入口：`models/v4_modules/builder.py → V41Builder`；
- 运行期封装：`models/deepseek.py → DeepseekModel`（embed → layers → HC 收尾 → output_norm）与 `DeepseekForCausalLM`（lm_head、Sampler、`MTP_module=DFlash`、EPLB 初始化、userbuffer 分配）；
- 单层实现在 `models/decoder_layer.py`，attention 细节在 `models/v4_modules/attn.py`：Q/KV 投影 → `Compressor` 压缩 KV → MQA 稀疏 index topk → SWA+CA 索引拼装 → `prefill_attn_varlen_sparse` / `decode_mla_mqa_sparse`（`layers/attention_backend.py`）；
- 特色模块：`hc.py`（多路残差 `hc_mult` + `mega_mhc` 融合 post/pre/norm）、`engram.py`（ngram hash 稀疏表，跨 ENP 组 gather）、`yoco.py`（prefill 在 `n_prefill_layer` 处切 compact/mask 视图）。

### 6.2 并行组

`parallel_utils/parallel_state.py → ParallelProcessGroup.create_process_groups` 一次性建好：

| 组 | 维度 | 用途 |
|---|---|---|
| `world` | 全局 | 基础通信 |
| `dp` | Attention DP | 每个 rank 持有一份 token 副本，driver 独占 sampler |
| `cp` | Context Parallel | 长序列切分；CP>1 时额外建 `MessageQueue`（shm 广播） |
| `ep` / `ep_in_dp` | Expert Parallel | MoE 专家切分，`ep_in_dp` 支持"DP 内再分 EP" |
| `enp` | Engram Parallel | Engram 稀疏表按词表分片 |

- **Attention DP**：`model_runner.py` 中 `is_driver_worker` 决定谁建元数据、谁独占采样；
- **CP**：prefill 用 mirror 布局（`prepare_for_mirror_cp` + `prepare_cp_mirror` kernel 生成 index），通信走 `CPManager`（`parallel_utils/cp.py` 的 `session/all_gather/copy_all_gather_result`），buffer 由 `userbuffer.allocate_cp` 按 `get_max_ag_bytes_per_rank` 预估；
- **MoE EP**：`DeepseekMoE`（`v4_modules/mlp.py`）用 `deep_ep.EPBuffer` 的 dispatch/combine，或走 `deep_gemm.SymmBuffer` 的 mega-MoE 单 kernel；buffer 由 `userbuffer.allocate_ep / allocate_sym_buffer` 分配；
- **EPLB**：见 6.4。

生产选型结论（`doc/inference_deployment_qa.md`，代码可印证）：

- Prefill：EP2–8 / DP2–8，**用 HBM 允许的最小 EP/DP**——prefill 每专家 batch 已足够大，小组反而降低负载不均与 NVLink 流量；
- Decode：EP64–128（Wide-EP）——显著降低每步 MoE 的访存流量，配合 EPLB 拉高 TPS；
- **暂不用 TP/CP**：TP 通信开销高；CP 实测端到端最多慢 5%，且会恶化专家负载均衡、增加 kernel 与 CPU 开销。

### 6.3 权重加载与量化

`model_loader.py` + `models/deepseek.py:load_model` 分三步：

1. `prepare_hf_coverage` + `build_model_on_meta`：先在 meta 设备上建结构，不占显存；
2. 逐参数 `materialize_hf_parameter`：Engram 可放 CPU；路由专家在 mxfp4 时按 packed FP4 处理；
3. `load_hf_checkpoint`：校验形状与覆盖率，带 30 分钟 watchdog。

量化：MXFP8 块大小 32（`linear.py:get_fp8_casting_granularity`）；路由专家可 FP4（`process_moe_weight` 做 per-token cast 到 e2m1 并重排 scale layout）；mega-MoE 权重经 `transform_weights_for_mega_moe` 重排；主 KV 的 FP4 每 16 值一个 scale、其余 32（`derive_main_kv_cache_num_per_channels`）。

### 6.4 EPLB（专家负载均衡）

三阶段闭环：

1. **统计**：`eplb/__init__.py:ExpertLoadBalancer` 维护 `expert_count`，每 step 由 kernel `update_eplb_step` 滚动更新（窗口 `DEEPINFER_EXPERT_COUNT_WINDOW_SIZE` 默认 100），decode 时最后一个 MoE 层触发 `_finish_decode_step`；
2. **决策**：每 `DEEPINFER_EXPERT_REARRANGEMENT_STEP_INTERVAL` 步调 `_rearrange_experts` → `_aggregate_local_history`（按 `layer % size` 分派 reduce）→ `policy.schedule_experts_distributed`（先 `eplb_replicate` 给热点逻辑专家加副本，再用 `eplb_batch_greedy` 逐层贪心最小化最大 rank 负载）；
3. **搬移**：`shuffle.py` —— 节点内走 IPC / SHMEM UDMA（`..._intranode`），跨机走 `batch_isend_irecv` P2P 分桶。

指标：`_log_rearrangement_metrics` 输出 rank_balance / logical_balance，`moe_load_balance_ratio` 经 sampler post_func 上报。

---

## 7. 投机解码：DFlash / DSpark

- **挂载**：`V41Builder` 在 lm_head 之后追加 `nextn` 个 `DFlashNextPredictHeadHC`；运行时 `models/mtp/dflash.py:DFlash` 取 `model_modules[num_layers+2:]`；
- **起草**：`main_kv_proj` 把 target 层特征写成 draft 用的主 KV（`update_main_cache`），`forward_drafts` 跑 draft 层，`sample_drafts` 采样并写 `mtp_info_pool`；
- **验证**：`layers/target_sampling.py` 的 `TargetSampling.decode_forward` 用 `prepare_verification_input` 做并行验证，返回 `VerifiedContext`（`golden_tokens` / `last_valid_offset`）；
- **变长验证**：`DEEPINFER_ENABLE_MTP_VARLEN=1` 时，worker 用 `compute_seqlens_q_by_confidence_rates`（`tilelang_ops/schedule_mtp_varlen.py`）按置信度动态决定验证长度，配合 `DEEPINFER_USE_NEXTN_DECODE`（默认 5）控制最大草稿长度；
- **图化**：`worker/dflash_cuda_graph_runner.py` 按 `num_seqs` 捕获 `run_drafts`；`target_sampling_cuda_graph_runner.py` 复用主图显存池——**投机解码也被塞进了 CUDA Graph**，这是延迟能压住的原因；
- **DP 一致性**：`DEEPINFER_MTP_DP_SYNC_ALGORITHM` 决定各 rank 如何对齐 draft 宽度（`auto/simple/complex`），必须所有 rank 用同一算法。

---

## 8. 内核层与双硬件后端

### 8.1 内核清单与调用点

| 内核库 | 用途 | 调用点 |
|---|---|---|
| FlashMLA | MLA / 稀疏 attention 前反向 | `layers/attention_backend.py`（`flash_mla_sparse_fwd`、`flash_mla_with_kvcache`、`fused_norm_rope_attn_rope_cast`） |
| DeepGEMM | FP8 GEMM、SymmBuffer | `layers/linear.py`、`v4_modules/{mlp,attn,index_attn,engram,hc}.py`、`vision_encoder/vit.py` |
| DeepEP | MoE dispatch/combine | `parallel_utils/parallel_state.py`、`userbuffer.py` |
| DeepSelect | 稀疏 top-k 选择 | `layers/sampler_utils.py`、`v4_modules/index_attn.py`、`models/mtp/dflash.py` |
| TileKernels | 融合算子基础库 | `tilelang_ops/*` 编译期依赖 |
| TileLang 自研 op | 采样、KV 存取、元数据准备等 | `tilelang_ops/{cuda,asc}/*.py` |

### 8.2 平台抽象与内核路由

```mermaid
flowchart TB
    A["入口 import deepinfer"] --> B["deepinfer/__init__.py<br/>按 accelerator-arch 挂 _so/<tag>"]
    B --> C["platform.py<br/>accelerator_kind() → PlatformGPU / PlatformNPU"]
    C -->|GPU| D1["tilelang_ops_backend = cuda<br/>distributed_backend = nccl<br/>fp8_sf_type = int32"]
    C -->|NPU| D2["tilelang_ops_backend = asc<br/>distributed_backend = hccl<br/>fp8_sf_type = int16"]
    D1 --> E["tilelang_ops/ops.py<br/>import 对应目录并 re-export *_tl"]
    D2 --> E
    E --> F1["tilelang_ops/cuda/*.py"]
    E --> F2["tilelang_ops/asc/*.py"]
    F2 --> G["npu_ops/patch_imports.py<br/>替换 flash_attn 接口"]
```

- `platform.py`：`PlatformGPU` / `PlatformNPU` 定义后端名、通信后端、FP8 scale 类型；NPU 侧还额外做三件事——校验 `CUDA_VISIBLE_DEVICES == ASCEND_RT_VISIBLE_DEVICES`、设 `TILELANG_DEFAULT_TARGET=ascend`、通过 ctypes 调 `libascendcl.so` 做 host 内存 pin/unpin；
- `tilelang_ops/ops.py`：**唯一路由点**，按后端 import 整个目录并把所有 `*_tl` 工厂提升为模块属性；某后端缺某 kernel 时抛 `KernelUnavailableError`（测试里会转成 skip）；
- `tilelang_ops/lazy.py`：把 `tilelang.jit` 换成懒编译，缩短 import 时间；
- C++ 侧用 `WITH_NPU` 宏分支（`csrc/cuda_utils.hpp`），`asc_utils.cpp` 与 `cuda_utils.cpp` 导出同名函数（`alloc_tensor` / `export_ipc_tensor` / `import_ipc_tensor`），上层无感知。

### 8.3 C++ 扩展五件套

`csrc/pybind.cpp` 注册的模块：

| 模块 | 作用 | 说明 |
|---|---|---|
| `engine` | `Sequence` / `Scheduler` / `BlockManager` / 元数据准备 / 输出池 | 由 `pybind_sequence` + `pybind_scheduler` + `pybind_output` 汇聚 |
| `shm_broadcast` | 进程间 SPMC 共享内存环 | 多 reader 游标 + release/acquire + 背压自旋；Python 侧 `distributed/shm_broadcast.py:MessageQueue`，跨机自动回退 ProcessGroup |
| `copy_streams` | 批量 H2D 拷贝 | 小于 64KiB 的张量聚合到 pinned staging；CUDA 用 `cuMemcpyBatchAsync`，NPU 用 `aclrtMemcpyAsync` |
| `graph_timer` | CUDA Graph / event 探针 | 仅 CUDA 实现，`graph_timer_asc.cpp` 全部抛 "not implemented yet" |
| `eplb`（仅 NPU） | UDMA 专家权重搬运 | 基于 ACLSHMEM：`create_mirror` / `submit_read` / `barrier_all` |

### 8.4 构建链路

```
build.sh  (要求 DEEPINFER_ACCELERATOR=nvidia|ascend)
  ├─ pip install requirements-<accel>.txt
  ├─ scripts/build_vendor.sh     # submodule 打 wheel：DeepSelect / FlashMLA / DeepEP / DeepGEMM
  └─ scripts/build.sh build      # 编译 csrc + tilelang ops
        └─ build/<tag>  →  软链到 deepinfer/_so/<tag>
```

- `setup.py`：`COMMON_SOURCES` 双栈共用；NPU 追加 `asc_utils.cpp`、`graph_timer_asc.cpp`、`eplb/asc/udma_copy.{cpp,asc}`，用 `NpuExtension` + `libshmem`；
- Ascend 的 `.asc` 文件由 `bisheng --npu-arch=${ASCEND_NPU_ARCH:-dav-3510}` 编译，带 sha256 指纹缓存；
- 相关环境变量：`DEEPINFER_ACCELERATOR`、`DEEPINFER_SHMEM_ROOT`、`ASCEND_HOME_PATH`、`ASCEND_NPU_ARCH`、`MAX_JOBS`。

---

## 9. 构建、运行与可观测

### 9.1 最小运行方式

```python
from deepinfer.entrypoints.llm import LLM
from deepinfer.sampling_params import SamplingParams

llm = LLM(model="deepseek-ai/DeepSeek-V4.1-Flash-1017")
outputs = llm.generate(["用三句话解释 MoE"], SamplingParams(temperature=0.6, max_tokens=256))
```

`LLM.generate` 内部：批量 `add_request` → `_run_engine` 步进 → 解码。`LLM.__init__` 默认 `disable_log_stats=True`、`stop_preempted_request=True`，并把 `EngineArgs` 的 `offline_inference` 置 True（离线场景没有 P/D 分离与外部负载均衡）。

### 9.2 常用环境变量（摘自 `deepinfer/environ.py:envs`）

| 变量 | 默认 | 作用 |
|---|---|---|
| `DEEPINFER_ACCELERATOR` | `nvidia` | 选择 GPU / Ascend 构建与运行栈 |
| `DEEPINFER_ZERO_OVERHEAD_SCHEDULING` | 引擎相关 | 异步调度开关（NORMAL/COMPLETION 默认开） |
| `DEEPINFER_ENFORCE_EAGER` | 关 | 全局禁用 CUDA Graph，调试用 |
| `DEEPINFER_CUDAGRAPH_BATCH_SIZE_INTERVAL` | 8 | Graph 桶粒度 |
| `DEEPINFER_KV_BLOCK_ALLOCATOR` | `freelist` | `freelist` / `buddy` 二选一 |
| `DEEPINFER_NUM_STATE_SLOTS_RATIO` | 1.2 | state slot 预留比例 |
| `DEEPINFER_USE_NEXTN_DECODE` | 5 | 投机解码最大草稿长度，0 关闭 |
| `DEEPINFER_ENABLE_MTP_VARLEN` | 关 | 置信度驱动的变长验证 |
| `DEEPINFER_MTP_DP_SYNC_ALGORITHM` | `auto` | 各 rank draft 宽度对齐算法 |
| `DEEPINFER_YOCO_PREFILL_TRUNCATION_MODE` | `off` | `off` / `mask` / `compact`，SWA 有界重放 |
| `DEEPINFER_YOCO_PREFILL_KEEP_TOKENS` | 0 | 截断时保留的尾部 token 数（需 ≥ 窗口 + 回溯长度） |
| `DEEPINFER_BATCH_INVARIANT` | 关 | 批不变推理（不同 batch 组合结果一致） |
| `DEEPINFER_PREFILL_ATTEMPT_INTERVAL` | 70 | 集体 prefill 尝试间隔（ALL 点） |
| `DEEPINFER_PREFILL_ANY_ATTEMPT_INTERVAL` | 100 | 保底间隔（ANY 点） |
| `DEEPINFER_EXPERT_REARRANGEMENT_STEP_INTERVAL` | 未设 | EPLB 重排周期 |
| `DEEPINFER_NCCL_NUM_SMS` | 32 | NCCL 可用 SM 数（也影响 process group 配置） |
| `DEEPINFER_PROFILE_HTTP_ENABLE` / `_PORT_BASE` | 关 / 6070 | HTTP profile 服务 |
| `DEEPINFER_LOGGING_INTERVAL_STEP` | 100 | 统计日志间隔 |

### 9.3 可观测性

- `engine/stats_logger.py`：`StepStats / Aggregates / Window`，统计 TPS、MFU、nextn 接受率、MoE 负载均衡比、KV/state 占用、TTFT，后台线程统一输出；
- `engine/profile_server.py`：每个 engine 进程一个 asyncio HTTP 服务（端口 `base + gpu_id`），`POST /profile` 抓取一段 step 导出 chrome trace；
- `worker/cuda_graph_runner.py` + `csrc/graph_timer`：既用于性能剖析，也用于验证 Graph 捕获的正确性；
- `timer.py` / `cpu_timer.record("schedule")` 之类的埋点：可以把一步拆成 schedule / clone / run_workers / pre_sampler_sync 分段计时。

---

## 10. 工程实践与学习要点

### 10.1 值得抄的 5 个设计

1. **控制面/数据面分离**：调度、块管理、元数据准备全在 C++ 且释放 GIL；Python 只做模型与并行策略。避免了 Python 逐 step 的高频开销。
2. **zero-overhead 调度**：不是"优化调度算法"，而是**改变执行顺序**——把上一步的收尾挪到下一步 forward 之后，用 GPU 时间掩盖 CPU 时间。
3. **批不变推理（batch invariant）**：`DEEPINFER_BATCH_INVARIANT=1` 时不同 batch 组合得到一致结果，配合固定 `seq_seed` 得到**确定性采样**。这是可复现实验与线上问题定位的基础。
4. **Graph 桶化**：`build_graph_batch_sizes`（2 的幂 + 固定间隔桶）+ `bisect_left` 选择，既覆盖常见 batch 又不会捕获过多图；采样、draft 也各自有 runner 并复用主图显存池。
5. **双栈同源**：`platform.py` 决定后端 → `ops.py` 唯一路由 → C++ 用同名函数 + 宏分支。新增硬件只需要补一个后端目录，主逻辑零改动。

### 10.2 读源码的推荐顺序

```
1. entrypoints/llm.py            → 先搞清对外 API 与批量提交
2. engine/llm_engine.py:step()   → 抓住每步的固定节拍
3. worker/worker.py              → 四段式编排 + ZOS 的"延后一步"
4. csrc/engine/scheduler.hpp     → 队列、抢占、chunked prefill、DP 投票
5. csrc/engine/block_manager.hpp → KV block 与引用计数
6. worker/model_runner.py        → 元数据 → 模型 → 采样
7. models/deepseek.py + v4_modules → 模型结构与 MLA/MoE
8. parallel_utils/ + eplb/       → 并行组与专家均衡
9. tilelang_ops/ops.py + cuda/asc → 内核路由与双栈实现
10. csrc/                        → 只在需要深挖数据面时进入
```

### 10.3 容易踩的认知误区

- **不是 vLLM 的简单 fork**：README 致谢里承认起源于 vLLM，但调度器（ZOS、DP 投票）、并行（Wide-EP + EPLB）、模型（V4.1 的 HC/Engram/Compress）、内核（TileLang 双栈）都已重写。
- **前缀缓存不在本仓库**：`cached_hit_tokens` 是外部注入的，block 级哈希与分布式 KV 存储都在未开源部分；想学 prefix caching 应去看 vLLM/SGLang。
- **`RequestOutput` 生命周期只有一步**：`step()` 返回的对象下一步会被回收，跨步保留必须 `pool.clone`，否则拿到悬垂指针。
- **`SchedulerOutputs.clone_states/clone_blocks/zero_states` 是零拷贝借用**：禁止跨 step 持有。

---

## 11. 关键文件 / 类索引

| 模块 | 文件 | 关键符号 | 优先级 |
|---|---|---|---|
| 接入 | `deepinfer/entrypoints/llm.py` | `LLM.generate` / `_add_request` | ★★★ |
| 引擎主循环 | `deepinfer/engine/llm_engine.py` | `LLMEngine.step` / `_execute_model_async_step` / `DeferredRelease` | ★★★ |
| 调度（C++） | `csrc/engine/scheduler.hpp` | `schedule` / `_preempt` / `_append_slot` / `_schedule_zos_prologue` / `fork_seq` | ★★★ |
| 块管理 | `csrc/engine/block_manager.hpp`、`block_allocator.cpp` | `BlockManager` / `FifoBlockAllocator` / `BuddyBlockAllocator` | ★★★ |
| 输入元数据 | `csrc/engine/input_metadata/prepare_tensor_input_v4.cpp` | `prepare_prompt_v4` / `prepare_decode_v4` / `BlockLoadPlan` | ★★★ |
| 采样输入 | `csrc/engine/prepare_sample.cpp` | `prepare_sampler_inputs` | ★★☆ |
| 输出池 | `csrc/engine/outputs.hpp` | `RequestOutputPool` / `RequestOutput` | ★★☆ |
| 序列状态 | `csrc/engine/sequence.hpp`、`deepinfer/sequence.py` | `SequenceStatus` / `SamplerOutput` | ★★☆ |
| Worker 编排 | `deepinfer/worker/worker.py` | `execute_model_step` / `_correct_seqlens_qk` | ★★★ |
| 模型运行器 | `deepinfer/worker/model_runner.py` | `execute_main_model` / `execute_sample` | ★★★ |
| Graph | `deepinfer/worker/cuda_graph_runner.py` | `build_graph_batch_sizes` / `capture` / `replay` | ★★☆ |
| KV 内存 | `deepinfer/worker/cache_engine.py` | `get_cache_block_size` / `StateBlock` / `GPUCacheInterface` | ★★☆ |
| 模型 | `deepinfer/model_executor/models/deepseek.py` | `DeepseekModel` / `DeepseekForCausalLM.load_model` | ★★★ |
| 模型构建 | `deepinfer/model_executor/models/v4_modules/builder.py` | `V41Builder` | ★★☆ |
| Attention | `deepinfer/model_executor/models/v4_modules/attn.py`、`layers/attention_backend.py` | `V4Attention` / `prefill_attn_varlen_sparse` | ★★★ |
| MoE | `deepinfer/model_executor/models/v4_modules/mlp.py` | `DeepseekMoE` | ★★☆ |
| 并行组 | `deepinfer/model_executor/parallel_utils/parallel_state.py` | `ParallelProcessGroup.create_process_groups` | ★★★ |
| CP | `deepinfer/model_executor/parallel_utils/cp.py` | `CPManager` | ★★☆ |
| EPLB | `deepinfer/model_executor/eplb/{__init__,policy,shuffle}.py` | `ExpertLoadBalancer` / `schedule_experts_distributed` | ★★☆ |
| MTP | `deepinfer/model_executor/models/mtp/dflash.py` | `DFlash.forward_drafts` / `sample_drafts` | ★★☆ |
| 平台抽象 | `deepinfer/platform.py`、`deepinfer/__init__.py` | `PlatformGPU` / `PlatformNPU` / `_so` 挂载 | ★★★ |
| 内核路由 | `deepinfer/model_executor/layers/tilelang_ops/ops.py` | 后端 import 与 `*_tl` 提升 | ★★★ |
| 环境变量 | `deepinfer/environ.py` | `class envs` | ★★☆ |
| C++ 注册 | `csrc/pybind.cpp` | 模块装配 | ★★☆ |
| 共享内存 | `csrc/shm_broadcast.cpp`、`deepinfer/distributed/shm_broadcast.py` | SPMC 环 / `MessageQueue` | ★☆☆ |
| 构建 | `build.sh`、`scripts/build*.sh`、`setup.py` | 双栈编译 | ★★☆ |
| 可观测 | `deepinfer/engine/stats_logger.py`、`profile_server.py` | TPS/MFU/TTFT 指标、HTTP profile | ★★☆ |
| 生产架构 | `doc/inference_deployment_qa.md` | E/P/D、Wide-EP 选型、72h KV | ★★★ |

---

> 本文基于本仓库本地代码快照整理，未覆盖未开源的 **分布式 KV Cache 存储、Prefill/Decode/VE 负载均衡、E/P/D 部署编排**；涉及这些部分时以 `doc/inference_deployment_qa.md` 的描述为准。
> 文档中的行号与函数名以快照为准，仓库升级后可能偏移，检索时请以符号名为关键词。
