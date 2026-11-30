# Full-Extension PostgreSQL 18 镜像说明

构建文件位于仓库根目录 [Dockerfile_pg_pgmq](../../Dockerfile_pg_pgmq)，镜像标签为 `postgres-full:18-bookworm`（同时兼容标签 `postgres-pgmq:18.1-bookworm-pgmq`）。

## 1. 内置核心扩展（共 93 个可用扩展）

| 类别 | 已内置扩展 |
| :--- | :--- |
| **消息队列与任务调度** | `pgmq` (`v1.13.2`)、`pg_cron`、`pg_background`、`pgq` |
| **AI 向量、检索与图计算** | `vector` (`pgvector`)、`pg_textsearch` (BM25)、`rum`、`pg_similarity`、`age` (Apache AGE 图数据库) |
| **分区、时序与高维统计** | `pg_partman`、`timescaledb`、`roaringbitmap`、`hll`、`tdigest`、`first_last_agg`、`extra_window_functions` |
| **云原生数据类型与网络** | `pg_uuidv7`、`ip4r` (IPv4/IPv6 CIDR 索引)、`semver`、`http`、`pg_rrule`、`unit` |
| **地理空间 GIS** | `postgis`、`postgis_raster`、`postgis_topology`、`pgrouting`、`h3` |
| **审计、调优、膨胀回收与 CDC** | `pgaudit`、`pg_repack`、`pg_squeeze`、`hypopg`、`pg_hint_plan`、`pg_qualstats`、`pg_stat_kcache`、`pg_wait_sampling`、`powa`、`wal2json`、`pglogical`、`plpgsql_check`、`pg_dirtyread`、`pgtap` |
| **官方 Contrib 扩展** | `pg_stat_statements`、`pgcrypto`、`uuid-ossp`、`pg_trgm`、`btree_gin`、`btree_gist`、`ltree`、`hstore`、`citext`、`postgres_fdw` 等 45+ 项 |

## 2. 编译镜像

```bash
docker build -f Dockerfile_pg_pgmq \
  -t postgres-full:18-bookworm \
  -t postgres-pgmq:18.1-bookworm-pgmq .
```

## 3. 启动本地共享实例

```bash
docker run -d \
  --name postgres \
  --restart unless-stopped \
  --shm-size=1g \
  --log-opt max-size=50m \
  --log-opt max-file=2 \
  -p 5432:5432 \
  -e POSTGRES_USER=postgres \
  -e POSTGRES_PASSWORD=postgres \
  -e TZ=Asia/Shanghai \
  -e PGDATA=/var/lib/postgresql/18/docker \
  -v /etc/localtime:/etc/localtime:ro \
  -v postgres-data:/var/lib/postgresql \
  postgres-full:18-bookworm \
  postgres \
    -c shared_preload_libraries=pg_cron,pg_stat_statements,pgaudit,pg_hint_plan,timescaledb \
    -c cron.database_name=postgres
```
