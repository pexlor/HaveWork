# 招聘脉搏 · 大厂招聘监测

一个前后端分离的大厂官网招聘监测工具：后端用 Go 定时抓取各公司官网公开接口，按天保存快照；前端用 React + ECharts 展示招聘总量趋势、招聘类型构成、岗位类型分布、公司对比与同步中心。

## 功能

- **每日定时采集**：默认每天 09:00（Asia/Shanghai）自动采集，可在页面「同步中心」修改为任意 `x 点 y 分`，保存后立即重算下次执行时间。
- **手动触发**：随时点击「立即同步」，后端互斥执行，页面自动轮询进度并在完成后刷新看板。
- **趋势曲线**：按公司或按岗位类型分组展示 7 / 30 / 90 天招聘数量变化；缺失日期保留断线，不伪造 0；历史趋势随每日快照逐步积累。
- **招聘类型区分**：按各官网公开接口口径区分社招 / 校招 / 实习，展示整体构成与每家公司岗位分布；仅采集单一社招接口的公司统一标注为社招。
- **多维筛选**：支持按公司、岗位类型组合筛选，KPI、趋势、岗位分布、职位样本同步联动。
- **岗位分类归一**：将各官网原始分类统一映射为 `技术 / 产品 / 运营 / 设计 / 数据 / 市场与销售 / 职能 / 内容 / 其他`。
- **同步可观测**：记录每次同步任务的触发方式、耗时、成功公司数、逐公司结果与错误信息。

## 已接入数据源

全部使用各公司官网公开接口，无需登录：

| 公司 | 公开接口 | 约在招数量 |
| --- | --- | --- |
| 腾讯 | `careers.tencent.com/tencentcareer/api/post/Query` | 1,600+ |
| 阿里巴巴 | `talent.alibaba.com` 校招/社招公开检索接口 | 3,800+ |
| 字节跳动 | `jobs.bytedance.com/api/v1/search/job/posts` | 10,400+ |
| 百度 | `talent.baidu.com/httservice/getPostListNew` | 1,500+ |
| 美团 | `zhaopin.meituan.com/api/official/job/getJobList` | 3,300+ |
| 快手 | `zhaopin.kuaishou.cn/recruit/e/api/v1/open/positions/simple` | 700+ |
| 网易 | `hr.163.com/api/hr163/position/queryPage` | 2,300+ |
| 小红书 | `job.xiaohongshu.com/websiterecruit/position/pageQueryPosition` | 800+ |
| 京东 | `zhaopin.jd.com/web/job/job_list` | 1,000+ |
| 小米 | `hr.xiaomi.com/website/api/agent/searchJobPage` | 3,600+ |
| 得物 | `careers.dewu.com/api/v1/search/job/posts` | 400+ |
| 腾讯互娱 | `careers.tencent.com/tencentcareer/api/post/Query`（`bgIds=956`） | 790+ |
| 携程 | `job.ctrip.com/api/hrrecruit/getJobAd` | 390+ |
| OPPO | `career.oppo.com/ats-candidate-api/open-api/position/queryPositionList` | 110+ |
| 荣耀 | `career.honor.com/wecruit/positionInfo/listPosition/...` | 410+ |
| vivo | `hr.vivo.com/api/social/webSite/portal/page` | 70+ |
| SHEIN | `careers.shein.com/api/v1/open/grw/front/jobPage` | 330+（仅中国岗位） |
| 华为 | `apigw-dgg-b0.huawei.com/.../recruitmentPosition/pub/getJobPage` | 440+ |
| 米哈游 | `ats.openout.mihoyo.com/ats-portal/v1/job/list` | 640+ |
| 中兴通讯 | `api.mokahr.com/api-platform/v1/jobs/zte` | 260+ |

> 各官网接口可能调整或限流；失败会记录在同步详情中，不影响其他公司数据入库。
>
> 口径说明：
>
> - 腾讯互娱为腾讯 IEG 子集，与「腾讯」全量岗位存在重叠；SHEIN 仅统计中国（CHN）岗位。
> - 招聘类型以官网公开接口实际返回为准：美团、小米、SHEIN 区分社招 / 校招 / 实习；网易区分社招 / 实习（派遣岗位归入社招）；得物按官网类型字段展示；其余适配器仅采集社招接口，统一标注为社招。
> - 小米接口未返回岗位类别，按岗位标题关键词归入统一岗位大类；京东、得物的部分岗位暂无官网直达详情链接。
> - 米哈游使用自建 ATS；若本地网络策略拦截其域名，可通过 `HTTPS_PROXY` / `HTTP_PROXY` 指定可用代理后再启动后端。

## 技术栈

- 后端：Go 1.24+、`net/http`、`modernc.org/sqlite`（纯 Go SQLite，WAL 模式）
- 前端：React 18、TypeScript、Vite 6、ECharts 5、lucide-react

## 目录结构

```text
backend/
  cmd/server/main.go            # HTTP 服务入口、定时任务启动
  internal/adapter/             # 20 家公司官网采集适配器
  internal/api/                 # REST API 与看板聚合
  internal/domain/              # 岗位分类归一规则
  internal/service/             # 同步服务与每日调度器
  internal/store/               # SQLite 存储
frontend/
  src/App.tsx                   # 仪表盘页面
  src/components/               # 趋势图、岗位环图
  src/api.ts                    # 后端请求封装
```

## 快速开始

需要 Go 1.24+、Node.js 20+。

### 1. 启动后端

```bash
cd backend
go mod download
go run ./cmd/server
```

默认监听 `:8080`，数据库位于 `backend/data/recruitpulse.db`。首次启动若库内无快照，会自动在后台执行一次全量采集。

常用参数 / 环境变量：

| 参数 | 环境变量 | 默认值 | 说明 |
| --- | --- | --- | --- |
| `-addr` | `ADDR` / `PORT` | `:8080` | HTTP 监听地址 |
| `-db` | `DB_PATH` | `./data/recruitpulse.db` | SQLite 文件路径 |
| `-cors` | `CORS_ORIGINS` | `http://localhost:5173,http://127.0.0.1:5173` | 允许的跨域来源，逗号分隔 |
| `-auto-initial-sync` | `AUTO_INITIAL_SYNC` | `true` | 首次无数据时是否自动采集 |

### 2. 启动前端

```bash
cd frontend
npm install
npm run dev
```

打开 <http://localhost:5173>。开发服务器会把 `/api` 代理到 `http://localhost:8080`，可用 `VITE_API_TARGET` 修改目标。

### 3. 生产构建

```bash
make build          # 生成 bin/recruitpulse 与 frontend/dist
```

前端为纯静态文件，可由任意 Web 服务器托管；若与后端同域部署可通过 `VITE_API_BASE` 指定 API 前缀。

## 采集与快照机制

- **采集粒度**：每家公司每个自然日（Asia/Shanghai）保留一条快照，唯一键为 `(company_id, snapshot_date)`。
- **同日覆盖**：同一天重复同步会覆盖当天快照，保证数据反映最新官网状态。
- **缺失日期**：某天没有快照时，趋势图对应点返回 `null` 并断线，不做补零处理；`delta` 仅在存在上一日快照时返回。
- **并发控制**：同一时间只允许一个同步任务；采集阶段各公司并发执行，单家公司内部按接口情况分页并发。

## API 一览

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| `GET` | `/api/health` | 健康检查 |
| `GET` | `/api/dashboard?days=30&company=all&category=all&groupBy=company` | 看板聚合数据；`days` 范围 7–365，`groupBy` 支持 `company` / `category` |
| `GET` | `/api/companies` | 各公司最新快照、招聘类型、归一分类、原始分类、地点分布 |
| `GET` | `/api/settings/schedule` | 读取每日定时设置与下次执行时间 |
| `PUT` | `/api/settings/schedule` | 更新定时，body：`{"hour": 9, "minute": 0}` |
| `POST` | `/api/sync` | 手动触发同步；202 已启动，409 已有任务进行中 |
| `GET` | `/api/sync/status` | 当前进行中的任务、最近一次任务与定时设置 |
| `GET` | `/api/sync/runs?limit=10` | 同步历史记录 |

## 扩展新公司

在 `backend/internal/adapter/` 下新建适配器并实现 `Adapter` 接口：

```go
type Adapter interface {
    Definition() model.CompanyDefinition
    Fetch(ctx context.Context, now time.Time) (model.AdapterResult, error)
}
```

`Fetch` 返回总职位数、原始分类计数、可选招聘类型/地点/样本职位；归一化由 `domain.NormalizeCategories` 统一完成。最后在 `adapter.DefaultAdapters()` 中注册即可，前端公司卡片、筛选与趋势会自动出现新公司。

## 说明

- 数据来自各公司官网公开接口，仅用于招聘趋势观察与个人分析，请遵守目标网站使用条款并避免高频请求。
- 首次运行只有当天一个数据点，连续运行后趋势曲线才会逐步完整。
- 若某公司接口临时不可用，本次同步会标记为「部分成功」并保留其他公司结果。
