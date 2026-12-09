# 搜索额度写盘与推理选号等待（2026-12-09）

数据显示，在 2.19 MB 的合成状态上，一次限额预留加退回平均耗时 35.81 ms。把账号、用户、密钥、请求历史各扩大到 100 倍后，同一操作耗时 4.64 s。一次失败的限额搜索会先保存预留，再保存退回。成功的限额搜索只保存预留。

## 测量方法

生产代码基线为 `7e49da8`。机器为 Intel Core i5-13400F（16 个逻辑 CPU），31 GiB 内存，Ubuntu 24.04.3，Linux 6.14.0-24-generic，linux/amd64，Go 1.27.4。基准用 `-cpu=4`。临时目录所在分区为本机 NVMe、ext4。数据由[基准源码](../../backend/internal/storage/state_write_benchmark_test.go)构造，只写入 `b.TempDir()`。

| 规模 | 账号 / 用户 / 密钥 | UsageRecords / Logs | 缩进 JSON 字节 | 紧凑 JSON 字节 |
|---|---:|---:|---:|---:|
| 1× | 12 / 8 / 16 | 3,200 / 320 | 2,190,670 | 1,465,960 |
| 10× | 120 / 80 / 160 | 32,000 / 3,200 | 21,856,462 | 14,623,708 |
| 100× | 1,200 / 800 / 1,600 | 320,000 / 32,000 | 218,514,382 | 146,201,188 |

每组共用一个授权分组和一个限额服务。账号可供选号，合成请求明细含请求 ID、账号、模型、耗时及 token 计数。下表为每个子基准三次操作的均值。字节分配量为 Go 堆累计分配，不是峰值驻留内存。两种编码都使用现有 State.MarshalJSON，在 s.mu 内计时；写盘项复用预编码的缩进字节，包含建临时文件、写、文件 Sync、Close 和 Rename。额度往返通过真实存储方法执行两次独立的加锁、编码、写盘及解锁。

| 规模 | MarshalIndent ms | Marshal ms | writeState ms | 额度往返 ms |
|---|---:|---:|---:|---:|
| 1× | 11.42 | 7.05 | 8.86 | 35.81 |
| 10× | 110.41 | 58.13 | 110.36 | 408.20 |
| 100× | 1,075.97 | 671.64 | 1,171.59 | 4,640.04 |

| 规模 | MarshalIndent B/op（次/op） | Marshal B/op（次/op） | writeState B/op（次/op） | 额度往返 B/op（次/op） |
|---|---:|---:|---:|---:|
| 1× | 15,059,642（804） | 5,734,296（19） | 1,245（16） | 22,923,712（107） |
| 10× | 164,096,672（62） | 29,264,533（5） | 1,256（16） | 187,899,800（86） |
| 100× | 1,568,915,445（72） | 805,226,981（47） | 1,256（16） | 4,564,258,968（271） |

### 一个额度写入者与四个并发选号者

写入者连续执行 64 次预留加退回。每个选号 goroutine 使用已授权密钥调用 AcquireAccountForKey，成功后立即释放，再间隔 1 ms 发起下一次调用。每个样本从调用前计到取得账号和租约为止，包含等锁、分组检查和实际选择，不计释放和间隔。四个 goroutine 的样本合并排序，以最近秩计算 p50 和 p99。该结果对应持续写入的闭环负载。

| 规模 | 成功选号样本数 | p50 ms | p99 ms |
|---|---:|---:|---:|
| 1× | 132 | 43.48 | 78.54 |
| 10× | 129 | 564.27 | 659.82 |
| 100× | 138 | 11,991.45 | 36,703.12 |

每档有 129–138 个成功选号样本，表中的 p99 都取该档第二慢的调用。

## 整份状态写盘清点

以下位置相对 `backend/internal/storage/`。**直接**表示函数自身调用 MarshalIndent(s.st) 和 writeState；**共享**表示通过 [saveGroupStateLocked](../../backend/internal/storage/groups.go#L272) 完成这两步。有 12 个直接编码点（包含该共享函数自身），另有 25 个调用共享函数的位置。均在已有 s.mu 内完成写盘。“普通请求”指推理生成与搜索。单独列出用户能触发的目录查询和用户中心操作。下表的管理端短路径均相对于 `/admin/api`。

| 普通请求 | HTTP / 任务 → 存储函数 | 位置 / 频率 |
|---|---|---|
| 搜索，是 | `/v1/search`、Messages 外部搜索或 Codex 独立搜索的外部服务分支 → serveExternalSearchQueries → searchWithFailover → ReserveSearchAttempt | search_pool.go:128，共享。每个限额服务的实际尝试预留一次，含批量中的各查询、故障转移和管理员测试。不限额服务直接返回。 |
| 搜索，是 | 同一搜索路径 → searchWithFailover → FailSearchAttempt；CancelSearchAttempt 是委托给它的入口 | search_pool.go:165，共享。失败且同月仍有已用额度时退回一次。成功只清内存冷却；预留之前被拒绝时无退回。 |
| 目录查询，间接 | GET `/v1/models` → SignalIfStale（10 分钟）→ Refresh → commitPartition → SaveCatalogPartition；管理端的 `/models/refresh`、`/checkin` 账号探活和后台启动刷新也可进入 | catalog_partition.go:49，共享。成功提交一个分区时一次，过期目录的异步刷新可与选号争锁。 |
| 目录查询，间接 | 同一刷新 → Reconcile / SyncDefaultModels → ApplyDefaultModels；管理员也可通过 `/admin/api/model-defaults` 手动应用 | model_defaults.go:121，共享。路由 revision 确有变化时整批写一次；内部逐模型 saveUnifiedModelLocked 使用 persist=false。 |
| 否 | `/admin/api/accounts/models` → SaveModelSnapshot | account_model_snapshot.go:50，直接。显式同步账号模型快照。 |
| 否 | `/admin/api/accounts` → 设置并发 SetAccountConcurrencyAndSave、导入 ImportAccountsAndSave、启停/暂停/清错 ChangeAccountAndSave | account_transaction.go:31、182、223，直接。各管理事务一次。删除经 RemoveAccountAndSave → removeAccountLocked（:134，共享）。 |
| 否 | `/login/complete`、`/provider-login` 和 `/provider-import` → BrowserLogins / ProviderLogins → UpsertAccountAndSave；`/accounts` 的账号协议设置 → Management.SetProtocol → CommitAccountConfiguration | account_transaction.go:78、account_protocol.go:25，直接。显式保存账号或修改协议时。 |
| 否 | `/groups`、`/groups/presets`、`/keys/group`、`/keys` → saveUnifiedGroup、deleteGroup、SetKeyGroupAndSave、AddKeyInGroupAndSave；`/keys` 的删除/启停 → ChangeKeysAndSave | groups.go:259、325、364、383，key_transaction.go:27，共享。各配置事务一次。 |
| 否 | `/admin/api/keys/budget` → SetKeyBudgetAndSave | budget.go:187，直接。设置或重置预算时。 |
| 否 | `/unified-models` → SaveUnifiedModel → saveUnifiedModelLocked（persist=true）或 DeleteUnifiedModel；`/model-policies` → setModelPolicy | unified_models.go:203、255，共享；model_policy.go:105，直接。显式变更时。 |
| 否 | `/pricing`、`/pricing/default` → SetPriceAndSave、SetDefaultPriceAndSave | pricing.go:108、143，直接。每次设置价格。 |
| 否 | `/settings`、`/prompts` → updateSettingsAndSave、SavePromptConfiguration；`/logs`、`/stats` 的清除操作 → ClearLogsAndSave、ClearStatsAndSave | model_settings.go:64、prompt_management.go:23、admin_reset.go:15、29，共享。各管理写操作。 |
| 否 | `/search-services` → SaveSearchService、DeleteSearchService、SetDefaultSearchService → mutateSearch | search_services.go:152，共享。服务配置修改时。 |
| 否 | `/proxies` → PutProxy、DeleteProxy、ImportProxies、BindProxy → mutateProxies；启动及每分钟 SweepProxyExpiry 也可进入 | egress.go:90，共享。显式管理操作或发现已启用代理到期时；扫描无到期代理直接返回。 |
| 否 | 首次 `/setup/install` → InstallInitialAdmin | installation.go:122，共享。首次提交管理员设置。 |
| 否 | `/admin/api/users` → SaveUser；`/user/api/profile` → UpdateUserProfile；`/user/api/password`、`/auth/recovery` → ChangeUserPassword 或 ResetVerifiedUserPassword → changeUserPassword | users.go:140、192、219，共享。各管理、用户或认证写操作。 |
| 否 | `/user/api/keys` → AddUserKeyAndSave、ChangeUserKeyAndSave | users.go:265、291，共享。用户创建、启停或删除自己的密钥。 |
| 否 | `/consumer/wallet`、`/consumer/plans`、`/consumer/subscription`、`/consumer/codes` → AdjustWallet、SavePlan、DeletePlan、ManageSubscription、GenerateRedemptions、DisableRedemption；`/user/api/redeem` → Redeem | consumer.go:32，共享。各方法经 consumerTransaction，变更成功后写。 |
| 否 | `/consumer/identity` → SaveIdentitySettings；`/user/api/identity`、`/auth/oauth/callback` → VerifyUserEmail、BindIdentity、UnbindIdentity | consumer_identity.go → consumerTransaction → consumer.go:32，共享。身份变更时。 |
| 否 | `/welfare`、`/claim` 和每日自动领取任务 → jobs.Rewards → SaveDailyReward | store.go:475，直接。外部每日签到状态确认或保存一次领取结果时。 |

**整份写盘与其他存储操作的区别。** 30 秒周期保存和退出保存走 Store.Save，在锁内编码元数据并取历史切片，解锁后才调用 writeStateFile 写历史。files.go:83 缩进的是元数据字段。推理续期可经 CommitAccountSession / CommitProviderCredentials → Save；已在进入 Save 前释放 s.mu。普通推理的准入/释放在内存中完成。成功与失败的费用结算经 Record 写增量 usage journal；缺初始快照时 Record 会先走 Save。推理健康与搜索服务冷却的内存更新本身不写整份状态。

## 复现

在本工作树根目录运行。空间需容纳生成的快照和临时替换文件，100× 档单份缩进 JSON 约 219 MB。

```sh
export PATH=/home/white/go/pkg/mod/golang.org/toolchain@v0.0.1-go1.27.4.linux-amd64/bin:$PATH
make frontend
cd backend
go test -run '^$' -bench '^BenchmarkStateWrite$/./^(MarshalIndent|Marshal|WriteState|QuotaRoundTrip)$' -cpu=4 -benchmem -benchtime=3x ./internal/storage
go test -run '^$' -bench '^BenchmarkStateWrite$/./^AdmissionDuringWrites$' -cpu=4 -benchtime=64x -timeout=30m ./internal/storage
```
