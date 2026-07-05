# CDE Drug Data Browser

国家药品监督管理局药品审评中心（CDE）药品数据爬虫与检索系统。全自动爬取 CDE 官网公开信息，支持每日增量更新、多字段搜索、版本快照回滚。

## Quick Start

```powershell
# 首次全量爬取（约 12 分钟）
.\build\crawl.exe

# 启动 WEB 界面
.\build\serve.exe
# → http://localhost:8080

# 每日增量更新（约 8 分钟）
.\build\crawl.exe --auto
```

## 数据规模

| 栏目 | 数量 | 说明 |
|------|------|------|
| 临床试验默示许可 | 23,056 条 | 受理号、药品名称、申请人、适应症 |
| 突破性治疗公示 | 469 条 | + 适应症、公示理由（含详情） |
| 优先评审公示 | 1,853 条 | + 适应症、审评理由（含详情） |
| 受理品种信息 | 16,461 条 | 受理品种 + 在审品种 |
| **总计** | **41,839 条** | 全部带详情字段 |

## 功能特性

### 爬虫
- **WAF 自动会话管理** — 自动处理 Wangsu WAF 挑战，获取 FSSBBIl1UgzbN7N80T/S cookies
- **全量爬取** — 遍历所有分页，pageSize 自适应（大部分 API 支持 1000，受理品种为 50）
- **增量爬取** — 按日期倒序检查，已存在且无变更的记录自动跳过，首次全量后每日仅需几秒
- **详情抓取** — 突破性治疗和优先评审的详情 API 并行抓取，3 并发 worker
- **增量保存** — 每完成一个栏目自动保存，爬取中断不丢失数据

### 检索
- **多字段筛选** — 受理号、药品名称、申请人、适应症 独立输入，AND 组合查询
- **来源分类** — 全部 / 临床试验 / 突破性治疗 / 优先评审 / 受理品种
- **版本切换** — 下拉选择任意历史快照，查看当时数据全貌
- **内联详情** — 点击行在本行下方展开详情面板

### 版本管理
- **每日快照** — 每次运行生成独立 JSON 快照，完整保留当日数据
- **变更检测** — SHA256 哈希对比，自动标记新增(green)、删除(red)、修改(orange)
- **历史回滚** — 可切换至任意历史快照查看

## 架构

```
┌─────────────────────────────────────────────┐
│                  爬虫流程                      │
│                                              │
│  GET main/xxgk/listpage/{id}                  │
│    → 返回 202 挑战页面 + 设置 WAF cookies     │
│  Sleep 2s (WAF 挑战间隔)                      │
│  POST /main/xxgk/getCliniCalList              │
│    → 200 JSON 数据（已认证）                  │
│  循环翻页直到最后一页或增量截止               │
└─────────────────────────────────────────────┘

┌─────────────────────────────────────────────┐
│              WEB 服务                         │
│                                              │
│  /              → index.html (搜索界面)       │
│  /api/search   → JSON (多字段筛选 + 分页)    │
│  /api/snapshots → JSON (快照列表)             │
│  /api/changes   → JSON (变更记录)             │
│  /api/record/detail → JSON (按需 CDE 详情)    │
└─────────────────────────────────────────────┘
```

## CDE API 映射

完整 API 映射见 [agents.md](agents.md) 第 11 节。核心端点为：

| 来源 | 列表 API | 参数 | 详情 API |
|------|---------|------|---------|
| 临床试验默示许可 | POST /main/xxgk/getCliniCalList | pageSize, pageNum, condition | 列表自带适应症 |
| 突破性治疗公示 | POST /main/breakthrough/getBreakthroughCureList | noticeType(0/1) | /getBreakthroughInfo(bcnidCODE) |
| 优先评审公示 | POST /main/priority/getPriorityApprovalList | noticeType(1/2) | /getPriorityApprovalInfo(pridCODE) |
| 受理品种信息 | POST /main/xxgk/getMenuListHc | statenow(0/1), year | 列表自带全部字段 |

## 搜索 API

```
GET /api/search?keyword=PD-1&section=breakthrough&accept_id=&drug_name=&company=&indication=&page=1&page_size=50
```

参数说明：
- `keyword` — 全字段模糊搜索
- `accept_id` — 受理号精确匹配
- `drug_name` — 药品名称模糊搜索
- `company` — 申请人模糊搜索
- `indication` — 适应症模糊搜索
- `section` — 来源筛选：all / clinical_trial / breakthrough / priority_review / acceptance
- `page`, `page_size` — 分页

## 技术栈

| 组件 | 技术 |
|------|------|
| 语言 | Go 1.25 |
| 外部依赖 | 无（仅标准库） |
| 存储 | JSON 文件 （每日快照） |
| 前端 | Go html/template + 原生 JS |
| 构建 | `go build` 单二进制 |

## 文件结构

```
drug_tool/
├── go.mod                        # 零外部依赖
├── build/
│   ├── crawl.exe                 # 爬虫
│   └── serve.exe                 # WEB 服务
├── cmd/
│   ├── crawl/main.go             # 爬虫入口
│   └── serve/main.go             # WEB 服务入口
├── internal/
│   ├── cde/client.go             # WAF 会话管理 + 分页
│   ├── cde/crawler.go            # 全量/增量爬取 + 详情
│   ├── models/models.go          # 数据模型
│   ├── db/store.go               # 快照存储 + 搜索
│   └── differ/differ.go          # 变更检测
└── data/                         # 运行时数据
    ├── snapshots/                # 每日快照 JSON
    ├── changes/                  # 变更记录
    └── current.json              # 最新完整数据
```

## 定时任务（每日自动更新）

```powershell
schtasks /create /tn "CDECrawl" /tr "C:\path\to\drug_tool\build\crawl.exe --auto" /sc daily /st 08:00
```

## License

MIT
