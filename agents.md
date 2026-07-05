# agents.md — 用药信息综合爬虫 + RAG 系统

**项目定位**：全自动爬取、清洗、结构化存储中文互联网公开用药信息，并提供基于 RAG 的自然语言问答能力。

**当前状态**：CDE（药审中心）爬虫已实现，41,839 条数据已入库。支持每日增量更新、多字段筛选、版本快照回滚。

**核心用户场景**：
1. "XX 药品的说明书是什么？"
2. "头痛 / 发热可以用什么药？"
3. "布洛芬和对乙酰氨基酚有什么区别？"
4. "XX 药和 YY 药能一起吃吗？"
5. "XX 药有什么副作用？"
6. "XX 药的用法用量是多少？"

---

## 1. 系统架构总览

```
┌──────────────────────┐
│     爬虫调度层        │  Scrapy / Playwright 分布式调度
├──────────────────────┤
│     数据清洗层        │  去重、标准化、冲突消解
├──────────────────────┤
│     存储层            │  PostgreSQL (结构化) + ChromaDB (向量)
├──────────────────────┤
│     RAG 检索层        │  Embedding → 多路召回 → 重排序
├──────────────────────┤
│     API 服务层        │  FastAPI → 用户查询
└──────────────────────┘
```

---

## 2. 数据源分级与爬虫策略

| 级别 | 数据源 | 结构化程度 | 爬取策略 |
|------|--------|-----------|---------|
| S 级 | CDE（药审中心）、NMPA（国家药监局）、药智网 | 高 | Go HTTP 客户端 + WAF 会话管理 |
| A 级 | 药品通（yaopinnet.com）、丁香园（drugs.dxy.cn）、百度百科 | 中高 | Go + colly 深度优先页面解析 |
| B 级 | 医脉通、用药助手、默沙东诊疗手册 | 中等 | 定时全量抓取 + HTML 转 Markdown |
| C 级 | 各类医院官网、贴吧经验帖 | 低 | 被动收录，仅做补充召回源 |

**反爬策略**：
- Wangsu WAF 会话管理（详见 CDE 分析章节）
- IP 代理池（付费住宅代理为主，数据中心代理兜底）
- 请求间隔随机化 + 浏览器指纹随机化
- 分布式爬虫专属队列 + 失败重试 + 指数退避

---

## 3. 数据模型

### 3.1 核心实体：`drugs`

| 字段 | 类型 | 说明 |
|------|------|------|
| `id` | UUID | 主键 |
| `name` | string | 通用名 |
| `aliases` | string[] | 别名 / 商品名 |
| `category` | string | 药品分类（OTC/处方/毒麻） |
| `dosage_form` | string | 剂型（片剂/胶囊/注射等） |
| `approval_number` | string | 国药准字 / 批准文号 |
| `manufacturer` | string | 生产厂家 |
| `ingredients` | jsonb | 有效成分及含量 |
| `indications` | text | 适应症 |
| `usage_dosage` | text | 用法用量 |
| `side_effects` | text | 不良反应 |
| `contraindications` | text | 禁忌 |
| `precautions` | text | 注意事项 |
| `drug_interactions` | jsonb | 药物相互作用 |
| `storage` | string | 贮藏条件 |
| `valid_until` | date | 有效期 |
| `source_url` | string | 来源 URL |
| `confidence` | float | 数据置信度 0~1 |
| `created_at` | timestamptz | 创建时间 |
| `updated_at` | timestamptz | 更新时间 |

### 3.2 辅助实体：`drug_interactions`

| 字段 | 类型 | 说明 |
|------|------|------|
| `id` | UUID | 主键 |
| `drug_a_id` | UUID FK | 药品 A |
| `drug_b_id` | UUID FK | 药品 B |
| `severity` | enum(major/moderate/minor) | 严重程度 |
| `description` | text | 相互作用描述 |
| `recommendation` | text | 用药建议 |
| `sources` | string[] | 证据来源 |

### 3.3 辅助实体：`symptom_drug_mapping`

| 字段 | 类型 | 说明 |
|------|------|------|
| `id` | UUID | 主键 |
| `symptom` | string | 症状（头痛/发热等） |
| `drug_id` | UUID FK | 关联药品 |
| `effectiveness` | float | 疗效评分 |
| `evidence_level` | enum(h/m/l) | 证据等级 |

---

## 4. RAG 检索与问答链路

```
User Query
   │
   ▼
┌─────────────────────┐
│ Query Rewriter      │  → 改写为更适合检索的形式
├─────────────────────┤
│ Multi-Route Searcher │
│   ├─ 语义检索 (ChromaDB / text-embedding-3-small)
│   ├─ 结构化查询 (PostgreSQL 药物属性过滤)
│   └─ 关键词检索 (BM25 / Postgres FTS)
├─────────────────────┤
│ Reranker            │  → Cohere / BGE-reranker 重排序
├─────────────────────┤
│ Context Builder     │  → 组装 prompt 上下文
├─────────────────────┤
│ LLM Generation      │  → GPT-4o 生成最终回答 + 引用标注
└─────────────────────┘
```

### 4.1 文本分块策略

- 按药品说明书的**天然章节**分块（适应症/用法用量/禁忌等）
- 块大小：256~512 tokens，overlap 32 tokens
- 每个块附带元数据：`drug_id`, `section`, `source_url`, `version`

### 4.2 多轮对话支持

- 维护 `conversation_id` 上下文窗口
- 对追问（如"那副作用呢？"）隐式补全药品实体

---

## 5. 数据冲突消解

同一药品多来源数据冲突时：

1. **优先级规则**：NMPA 官方 > 药智网 > 药品通 > 丁香园 > 百度百科
2. **版本化存储**：每次爬取为新版本，不覆盖，保留历史记录
3. **置信度公式**：`confidence = weight_source × freshness × completeness`
4. **人工审核接口**：预留标注平台导入/导出格式

---

## 6. 技术栈

| 层 | 技术选型 | 说明 |
|----|---------|------|
| 爬虫 | Go (标准库 net/http) | WAF 会话管理 + 全量/增量分页 |
| 存储 | JSON 快照文件 | 零依赖，每日版本化存储 |
| 变更检测 | SHA256 哈希 | 自动对比新增/删除/修改 |
| WEB 搜索 | Go net/http + html/template | 多字段筛选 + 内联详情 |
| 部署 | 单二进制文件 | 无需外部依赖，双击运行 |

---

## 7. 项目管理

### Phase 1：基础设施（预计 1-2 周）
- [ ] 项目脚手架：Python 虚拟环境、tox、pre-commit、pyproject.toml
- [ ] PostgreSQL schema 迁移（Alembic）
- [ ] ChromaDB 初始化 + 集合创建
- [ ] Docker Compose 编排（PG + Redis + ChromaDB + API）
- [ ] 基础配置管理（Pydantic Settings）

### Phase 2：核心爬虫（预计 2-3 周）
- [ ] S 级源：NMPA 药品数据库爬虫 + 解析
- [ ] A 级源：药品通 + 丁香园爬虫
- [ ] A 级源：百度百科药品条目爬虫
- [ ] 通用 HTML → Markdown 抽取管道（trafilatura / readability）
- [ ] 爬虫去重 + 增量更新机制
- [ ] IP 代理池集成

### Phase 3：数据清洗与入库（预计 1-2 周）
- [ ] 实体链接（同一药品多别名合并）
- [ ] 字段标准化（剂型、剂量单位归一化）
- [ ] 冲突检测与置信度计算
- [ ] 文档分块 + 嵌入 + 写入 ChromaDB
- [ ] 数据质量监控面板

### Phase 4：RAG 系统（预计 1-2 周）
- [ ] 多路检索实现（语义 + 结构化 + BM25）
- [ ] Reranker 集成
- [ ] Query Rewriter（含实体识别）
- [ ] 多轮对话管理
- [ ] 回答引用回溯（source URL + 原文段落）

### Phase 5：API 与产品化（预计 1 周）
- [ ] FastAPI REST API（查询 / 对话 / 药品详情）
- [ ] 流式输出（SSE）
- [ ] 错误处理 + 速率限制
- [ ] API 文档（OpenAPI）
- [ ] 可选的 Web 前端（简洁搜索框 + 对话界面）

---

## 8. 目录结构

```
drug_tool/
├── agents.md                     # 本文档
├── README.md                     # 项目说明
├── go.mod                        # 零外部依赖
├── build/
│   ├── crawl.exe                 # 爬虫可执行文件
│   └── serve.exe                 # WEB 服务可执行文件
├── cmd/
│   ├── crawl/main.go             # 爬虫入口
│   └── serve/main.go             # WEB 服务入口
│       └── templates/index.html  # 前端模板
├── internal/
│   ├── cde/
│   │   ├── client.go             # WAF 会话管理
│   │   └── crawler.go            # 全量/增量爬取 + 详情抓取
│   ├── models/models.go          # 数据模型
│   ├── db/store.go               # 快照存储 + 搜索
│   └── differ/differ.go          # 变更检测引擎
└── data/                         # 运行时数据目录
    ├── snapshots/                # 每日快照
    ├── changes/                  # 变更记录
    └── current.json              # 最新完整数据
├── data/
│   ├── models/                   # SQLAlchemy models
│   ├── migrations/               # Alembic
│   └── scripts/                  # 一次性数据脚本
├── tests/
│   ├── cde_test.go
│   ├── nmpa_test.go
│   └── integration_test.go
└── docs/
    └── datasource.md             # 各数据源字段映射说明
```

---

## 9. 约束与边界

- **法律合规**：仅爬取公开数据，不突破 robots.txt、登录墙（NMPA 等官网公共数据库除外）。不存储患者隐私数据。
- **数据时效性**：S/A 级源每周自动更新，B 级源每月更新。
- **回答免责**：所有 RAG 回答必须附带"本信息仅供参考，不构成医疗建议。用药请遵医嘱。" 免责声明。
- **依赖管理**：使用 `uv` / `pip-tools` 锁定依赖，Docker 构建可复现。
- **可观测性**：结构化日志（structlog）、爬虫成功率 + 数据覆盖率仪表盘。

---

## 10. 附录：数据源字段映射（示例）

见 [docs/datasource.md](docs/datasource.md) — 每个源与核心模型的字段映射关系，以及各自的爬取参数（请求头、频率限制、解析器选择器）。
---

## 11. CDE 药审中心 API 分析

### 11.1 网站架构

CDE（药品审评中心）网站使用 **Wangsu WAF**（网宿 Web 应用防火墙）做反爬保护。所有请求经过 WAF 过滤，静态资源和 API 端点均需通过 WAF 验证。

**访问流程**：
`
第一次 GET 请求 → WAF 返回 202（加密挑战页面 + 设置 FSSBBIl1UgzbN7N80T/S cookies）
第二次同会话请求 → WAF 验证通过，返回 200 真实页面
API 请求（同会话 cookies） → 直接通过，无需额外参数
`

### 11.2 WAF 机制详解

- **cookies**：FSSBBIl1UgzbN7N80T（长 token）和 FSSBBIl1UgzbN7N80S（短 token）
- **浏览器行为**：WAF JS 会拦截 AJAX，自动向 URL 追加加密参数 ?MmEwMD=<token>（其中 MmEwMD 解码为 2a00）
- **关键发现**：**使用有效 WAF session cookies 直接调用 API，无需 ?MmEwMD= 参数即可正常工作**
- **会话有效期**：目前测试约数分钟到数小时，建议每次爬取前刷新
- **爬虫策略**：Go HTTP client 自动管理 cookies + 首次 GET + 1.5s 延迟后再发请求

### 11.3 信息公开栏目清单

共 18 个信息公开子栏目，每个由唯一 classId 标识：

| classId | 栏目名称 | API Endpoint |
|---------|---------|-------------|
| 9f9c74c73e0f8f56a8bfbc646055026d | 受理品种信息(2 tabs) | /xxgk/getMenuListHc (statenow=0/1) |
| 369ac7cfeb67c6000c33f85e6f374044 | 审评任务公示 | /xxgk/getNewTaskList / /xxgk/getApprovalList |
| c528384dbd9f6691ff56f7e1167b4ad | 特殊审批 | /xxgk/getSpecialApproval |
| 1b85f03689d513e5cce1c6a3185af25 | 沟通交流 | /xxgk/getCommunicationList |
| 2f78f372d351c6851af7431c7710a731 | 优先评审公示(3 tabs) | /priority/getPriorityApprovalList (tab1/2) + /priority/queryObjectionResult (tab3) |
| da6efd086c099b7fc949121166f0130c | 突破性治疗公示(3 tabs) | /breakthrough/getBreakthroughCureList (tab1/2) + /breakthrough/queryObjectionResult (tab3) |
| 686e3f1c9b668b36f3a41bf56102e92b | 送达信息 | /xxgk/getDeliveryInfoList |
|  7edef25f1e7354bfd8490baa0ce056b | 共性问题 | /xxgk/getCommonQuestionList |
| 4b5255eb0a84820cef4ca3e8b6bbe20c | **临床试验默示许可** | /xxgk/getCliniCalList |
| 40868b5e21c038a6aa8b4319d21b07d | 上市药品信息 | /xxgk/getPostMarketList |
| a7aed094c29ae31467c0a35463a716e | 原辅包 | /xxgk/getYfbListHc |
|  406ac150906843c7fa86a1fedf4ee62 | 重点工作 | /keywork/getList |
| 6aa4f5f783c7c11b48851d2eecbfe7f1 | 三合一序列 | /xxgk/getThreeInOneList |
| c8d79e513a6df98adf05893281ace198 | 附条件批准品种 | /xxgk/getFtjpzqdList |
|  d287a1b944928aeacbb900cb6f6397b | 仿制药在审及批准 | /xxgk/getFzyzsspQkList |
| 58de668b34f53e8c2526c8dfab699dbf | 预算决算 | /xxgk/getYsjsList |
| 28a50ba4229862e29ebdf9765b5412ad | 其他公开信息 | /xxgk/getYsjsList |
| 940f6cce8604a8bb54b2ed4a24929c50 | 药品试验数据保护 | /xxgk/getYpsysjbhpzList |

### 11.4 API 端点细节

#### 11.4.2 临床试验默示许可

- **列表 API**：POST /main/xxgk/getCliniCalList
- **Content-Type**：pplication/x-www-form-urlencoded
- **请求参数**：pageSize(默认10)、pageNum(默认1)、condition(关键字搜索)
- **响应字段**：cceptid(受理号)、drgnamecn(药品名称)、companys(申请人)、lcmsxkIndication(适应症)、lcmsxkRegisterkind(注册分类)、
idCODE(详情ID)
- **总量**：约 23,056 条
- **注意**：暂无独立详情 API，需要分析前端 openPageDetail(nidCODE, bcaidCODE, type) 的跳转逻辑


### 11.4.1 受理品种信息

**结构**：2 个 Tab，同一个页面 (`classId=9f9c74c73e0f8f56a8bfbc646055026d`)

| Tab | 名称 | statenow | 列表 API | 搜索字段 |
|-----|------|---------|---------|---------|
| 1 | 受理品种目录浏览 | `0` | `/xxgk/getMenuListHc` | year, drugtype, applytype, acceptid, drugname, company |
| 2 | 在审品种目录浏览 | `1` | `/xxgk/getMenuListHc` | year, drugtype, applytype, acceptid, drugname, company |

**通用 API**：`POST /main/xxgk/getMenuListHc`
**参数**：`statenow`(0=受理/1=在审)、`year`(年度筛选)、`drugtype`(药品类型)、`applytype`(申请类型)、`acceptid`(受理号)、`drugname`(药品名称)、`company`(申请人)、`pageSize`、`pageNum`
**响应字段**：`acceptid`(受理号)、`drgnamecn`(药品名称)、`drugtype`(药品类型，如化药/治疗用生物制品)、`applytype`(申请类型，如进口/进口再注册/IND/NDA)、`companys`(申请人，多申请人用;分隔)、`createdate`(受理日期)、`registerkind`(注册分类，可选)、`acceptidCODE`(业务ID)
**注意**：两 Tab 返回完全相同的字段结构，仅 `statenow` 值不同
#### 11.4.3 突破性治疗公示

**结构**：3 个 Tab，同一个页面 (classId=da6efd086c099b7fc949121166f0130c)

| Tab | 名称 | noticeType | 列表 API | 数据量 |
|-----|------|-----------|---------|-------|
| 1 | 拟突破性治疗品种 |   | /breakthrough/getBreakthroughCureList | ~5 |
| 2 | 纳入突破性治疗品种名单 | 1 | /breakthrough/getBreakthroughCureList | ~464 |
| 3 | 异议论证结果查询 | — | /breakthrough/queryObjectionResult | 需提交查询 |

**Tab 1 & 2 通用参数**：pageSize、pageNum、cceptid、drugname、company
**Tab 1 & 2 列表响应字段**：cceptid(受理号)、drgnamecn(药品名称)、company(申请人)、pplyDate(申请日期)、
oticeDate(公示日期)、ndNoticeDate(公示结束日期)、
oticeType(类型)、cnidCODE/caidCODE/cceptidCODE(业务ID)、areDiseaseDrug(罕见病用药)
**详情 API**：POST /main/breakthrough/getBreakthroughInfo，参数 cnidCODE
**详情响应**：增加 instruction(适应症)、egisterkind(注册分类)、
oticeReason(公示理由)、cbDate(审评完成日期)、drugtype(药品类型)

**Tab 3：异议论证结果查询**
- **列表 API**：POST /main/breakthrough/queryObjectionResult
- **参数**：pageSize、pageNum、personName、personTelno
- **列表字段**：personName(提出人)、personUnit(单位)、personTelno(联系方式)、dissentState(审核状态)、eplyDate(回复日期)、dessentResult(采纳结论)、cdidCODE
- **详情 API**：POST /main/breakthrough/queryObjectionById
- **详情参数**：cdidCODE
- **详情字段**：增加 dissentAtts(附件列表)

#### 11.4.4 优先评审公示

**结构**：3 个 Tab，同一个页面 (classId=2f78f372d351c6851af7431c7710a731)

| Tab | 名称 | noticeType | 列表 API | 数据量 |
|-----|------|-----------|---------|-------|
| 1 | 拟优先审评品种公示 | 1 | /priority/getPriorityApprovalList | ~3 |
| 2 | 纳入优先审评品种名单 | 2 | /priority/getPriorityApprovalList | ~1,850 |
| 3 | 异议论证结果查询 | — | /priority/queryObjectionResult | 需提交查询 |

**Tab 1 & 2 通用参数**：pageSize、pageNum、cceptid、drugname、company
**Tab 1 & 2 列表响应字段**：cceptid(受理号)、drgnamecn(药品名称)、company(申请人)、pplyDate(申请日期)、
oticeDate(公示日期)、ndNoticeDate(公示截止日期)、areDiseaseDrug(罕见病用药)、pridCODE/paidCODE/cceptidCODE(业务ID)
**详情 API**：POST /main/priority/getPriorityApprovalInfo，参数 pridCODE
**详情响应**：增加 ormcn(剂型)、instruction(适应症)、
oticeReason(公示理由)、dosecn(给药方式)、paid(数字ID)
**noticeType 映射**：1=待纳入(拟优先)、2=已纳入、 =作废、3=终止程序

**Tab 3：异议论证结果查询**
- **列表 API**：POST /main/priority/queryObjectionResult
- **参数**：pageSize、pageNum、personName、personTelno
- **列表字段**：personName(提出人)、personUnit(单位)、personTelno(联系方式)、dissentState(审核状态)、eplyDate(回复日期)、dessentResult(采纳结论)、pdidCODE
- **详情 API**：POST /main/priority/queryObjectionById
- **详情参数**：pdidCODE
- **详情字段**：增加 dissentAtts(附件列表)

### 11.5 通用响应格式

`json
{
  "code": 200,
  "msg": "操作成功",
  "data": {
    "records": [{ ... }],
    "total": 23056,
    "size": 10,
    "current": 1,
    "pages": 11528
  }
}
`

页码错误时返回 {"code": 500, "msg": "页码参数超出查询范围！"}。

### 11.6 Go 爬虫实现策略

`
func crawlCDE() {
    // Step 1: 初始 GET 获取 WAF cookies
    resp, _ := client.Get(listPageURL)
    // Step 2: 等待 1.5s（WAF 要求的挑战间隔）
    time.Sleep(1500 * time.Millisecond)
    // Step 3: 带 cookies 调 API
    resp, _ = client.PostForm(apiURL, form)
}
`

核心注意事项：
- 使用 http.Client + jar (cookiejar) 自动管理 WAF cookies
- 在首次 GET listpage 和首次 API 调用之间加入 1~2 秒延迟
- 为每个爬取目标维护独立的 session（避免 cookies 污染）
- 会话超时后重新初始化（检测到 202 响应时走刷新流程）


