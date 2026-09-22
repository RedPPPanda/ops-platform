# Ops Platform 一体化部署指南

> 文档状态：现行通用部署说明。已有部署机的差异化升级以 `deployment-ops.md` 为准。

发布包 `ops-platform-<版本>-linux-<架构>.tar.gz` 是可离线交付的一体化安装包，包含：

- Ops Platform 静态后端二进制和 `/ops/` 前端静态文件
- PostgreSQL 16、Redis 7、Nginx 1.29 Alpine 官方容器镜像
- Docker Engine 29.3.1 Linux 静态运行时和 Docker Compose 5.1.4 插件
- 平台业务配置、Docker Compose 编排和后端最小镜像构建文件
- 主机预检、Docker 安装、初始化、启动和健康检查脚本

目标机不需要 Go、Node.js、pnpm、PostgreSQL、Redis、Nginx 或预装 Docker，可完全离线安装。

## 1. 支持范围与资源要求

- Linux amd64/x86_64 或 arm64/aarch64，发布包架构必须与主机一致
- systemd
- 最低 4 GB 内存，建议 8 GB 以上
- 至少 10 GB 可用磁盘，生产环境应根据 PostgreSQL 数据增长额外规划
- 默认对外端口 `9094`
- 自动安装 Docker 支持 Debian/Ubuntu 和 RHEL/Rocky/CentOS/Fedora 系列

脚本优先复用服务器已有 Docker。没有 Docker 时，会安装包内与 CPU 架构匹配的官方静态运行时、Compose 插件和 systemd 服务。Docker 官方认为静态二进制方式更适合测试或隔离环境，生产环境更推荐发行版软件仓库，以便持续获得安全更新；参见 [Docker Engine 二进制安装说明](https://docs.docker.com/engine/install/binaries/)。使用包内运行时后，应把 Docker 版本纳入定期安全升级计划。

## 2. 校验并解压

```bash
sha256sum -c ops-platform-<版本>-linux-amd64.tar.gz.sha256
tar -xzf ops-platform-<版本>-linux-amd64.tar.gz
cd ops-platform-<版本>-linux-amd64
sha256sum -c SHA256SUMS
```

发布包中的 `SHA256SUMS` 会校验后端、前端、配置、安装文件和离线镜像归档。

## 3. 安装前检查

```bash
sudo ./install.sh --check-only
```

检查内容包括：

- 操作系统、CPU 架构和 systemd
- 最低内存与磁盘空间
- 发布包完整性
- Docker daemon 和 Docker Compose；缺失时确认包内离线运行时可用
- 对外端口是否被其他程序占用

如果 Docker 尚未安装，`--check-only` 会直接报告，不会修改系统。

## 4. 一键安装

交互式安装：

```bash
sudo ./install.sh
```

自动确认安装 Docker 等操作：

```bash
sudo ./install.sh --yes
```

默认安装目录为 `/opt/ops-platform`。需要修改时：

```bash
sudo ./install.sh --yes --install-dir /data/ops-platform
```

安装脚本会依次完成：

1. 校验主机资源、CPU 架构和发布包内所有文件的 SHA-256。
2. 检查 Docker；缺失时安装包内 Docker Engine、Compose 和 systemd 服务。包内运行时不存在时才回退到发行版联网安装。
3. 安装程序文件，同时保留已有 `.env` 和 `data/`。
4. 离线加载 PostgreSQL、Redis 和 Nginx 镜像。
5. 随机生成数据库、Redis、JWT 和初始化管理员密码。
6. 用静态二进制在本机构建最小后端镜像，不访问镜像仓库。
7. 通过 Docker Compose 启动全部组件。
8. 等待 PostgreSQL/Redis 就绪并检查 `/health`，失败时输出后端日志。

安装成功后访问：

```text
http://<服务器IP>:9094/ops/admin/login
```

用户名为 `admin`，初始化密码保存在：

```text
/opt/ops-platform/INITIAL_ADMIN_PASSWORD
```

首次登录后立即修改密码，并妥善删除或限制该文件的访问权限。

## 5. 配置说明

运行配置位于 `/opt/ops-platform/.env`，权限为 `0600`：

```dotenv
PUBLIC_BIND_ADDRESS=0.0.0.0
PUBLIC_PORT=9094
POSTGRES_PASSWORD=...
REDIS_PASSWORD=...
JWT_SECRET=...
BOOTSTRAP_ADMIN_PASSWORD=...
PROMETHEUS_MAIN_URL=http://host.docker.internal:19090
BACKEND_IMAGE=ops-platform-backend:local
```

- 修改对外端口后执行 `docker compose ... up -d` 重新创建 Web 容器。
- Prometheus 在宿主机 `19090` 时可保留默认 URL；在其他服务器时填写实际地址。
- PostgreSQL 和 Redis 不映射宿主机端口，只允许 Compose 内部网络访问。
- 对外网络受限时可把 `PUBLIC_BIND_ADDRESS` 改为 `127.0.0.1`，再接入上层反向代理或 SSH 隧道。

出于安全考虑，发布包不会包含源码环境中的 SMTP 密码和飞书 Webhook 地址。外部通知通道应在新平台管理页创建。

## 6. 组件和数据目录

```text
/opt/ops-platform/
├── .env
├── INITIAL_ADMIN_PASSWORD
├── bin/                         # 静态后端二进制
├── frontend/                    # Vue 静态文件
├── configs/                     # 平台业务配置
├── deploy/                      # Compose、Nginx、后端镜像定义
├── images/                      # PostgreSQL/Redis/Nginx 离线镜像
├── runtime/                     # CA 证书和时区文件
│   └── docker/                  # 离线 Docker Engine 与 Compose
└── data/
    ├── postgres/                # PostgreSQL 持久化数据
    └── redis/                   # Redis AOF 数据
```

平台配置由后端管理接口写回 `configs/`。一体化安装包会以可写方式挂载该目录，并将目录权限交给后端容器运行用户；不要把该挂载改为只读，否则数据源、监控模板、告警规则和平台参数将无法保存。

升级或重新运行安装脚本不会覆盖 `.env` 和 `data/`。数据库数据、`.env` 和业务侧配置仍需定期备份。

## 7. 日常运维

以下命令假设使用默认安装目录：

```bash
cd /opt/ops-platform

# 状态
docker compose -f deploy/docker-compose.yml --env-file .env ps

# 日志
docker compose -f deploy/docker-compose.yml --env-file .env logs -f --tail=200

# 重启
docker compose -f deploy/docker-compose.yml --env-file .env restart

# 停止（保留数据）
docker compose -f deploy/docker-compose.yml --env-file .env down

# 启动
docker compose -f deploy/docker-compose.yml --env-file .env up -d

# 健康检查
curl -fsS http://127.0.0.1:9094/health
```

不要执行 `docker compose down -v`，也不要删除 `/opt/ops-platform/data`，否则可能丢失数据库数据。

## 8. 升级与回滚

升级前至少备份 PostgreSQL、Redis、`.env` 和当前安装目录。将新发布包解压后执行：

```bash
sudo ./install.sh --yes
```

脚本保留旧 `.env` 和 `data/`，更新程序/配置/镜像并重新创建容器。后端启动时会自动执行数据库迁移，因此生产升级仍必须先完成数据库备份。

程序回滚时可恢复旧版 `bin/`、`frontend/`、`configs/` 和 `deploy/`，重新构建后端镜像并执行 Compose；涉及数据库结构回滚时，应使用升级前的 PostgreSQL 备份。

## 9. 常见问题

### Docker 自动安装失败

检查主机是否具备 `iptables`、cgroup 和 64 位 Linux 内核等 Docker 前置条件。包内运行时安装后可用 `systemctl status docker containerd` 和 `docker info` 排查。Docker 官方列出的完整前置条件见二进制安装说明。

### 9094 端口被占用

安装前查看占用者：

```bash
sudo ss -ltnp | grep ':9094'
```

停止冲突服务，或预先在已有 `/opt/ops-platform/.env` 中修改 `PUBLIC_PORT`。

### 页面可打开但 API 失败

```bash
cd /opt/ops-platform
docker compose -f deploy/docker-compose.yml --env-file .env ps
docker compose -f deploy/docker-compose.yml --env-file .env logs --tail=200 backend
curl -v http://127.0.0.1:9094/health
```

### 初始化密码丢失

`BOOTSTRAP_ADMIN_PASSWORD` 只对数据库首次创建 `admin` 时生效。数据库已经初始化后，应通过管理员流程重置密码，不能简单修改 `.env`。

## 10. 在源码机生成完整发布包

源码机构建需要 Go、Node.js、pnpm、Docker 和 Compose。确保 Docker 中已有目标架构的官方镜像，或允许脚本自动拉取，然后执行：

```bash
./scripts/build_binary_release.sh 2026.08.03
```

输出文件：

```text
release/ops-platform-2026.08.03-linux-amd64.tar.gz
release/ops-platform-2026.08.03-linux-amd64.tar.gz.sha256
```

镜像使用 Docker 官方 `save/load` 机制离线交付，参考 [docker image save](https://docs.docker.com/reference/cli/docker/image/save/)。ARM64 发布包应在持有 ARM64 镜像的平台构建，或先显式拉取对应平台镜像后再执行 `GOARCH=arm64` 构建。
