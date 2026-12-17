# Cadence 月律

个人订阅与装备生命周期账本：记录订阅续费、支出，以及实体装备随时间的真实使用成本。

## 安装前准备

1. 在 1Panel 应用商店中部署 PostgreSQL，并确保应用容器可以访问它。
2. 构建并推送镜像（如果使用 Docker Hub 上已发布的镜像可跳过）：

   ```bash
   bash deploy/build.sh v1.0.0
   ```

   默认镜像名是 `zhangz1o/cadence`，可通过 `IMAGE_NAME=...` 覆盖；当前 compose
   使用 `zhangz1o/cadence:latest`。如果要固定版本，请把镜像 tag 改成对应版本。

3. 将本目录作为本地应用导入 1Panel。发布时把 `{{version}}` 目录重命名为实际版本号。

## 安装参数

- **HTTP 端口**：默认 `9004`，对应 1Panel 变量 `PANEL_APP_PORT_HTTP`；该变量同时控制容器监听端口和外部端口映射。
- **数据库服务**：选择已部署的 PostgreSQL 实例，1Panel 会自动创建数据库、用户和密码。

## 数据库初始化

镜像启动时会自动执行 `db/migrations` 下尚未应用的迁移，无需手工导入 SQL。

如果希望先把基础数据库初始化好，也可以在 1Panel 的 PostgreSQL 中直接导入 `0001_init.up.sql`；容器启动时会继续补齐后续迁移。

## 访问

公开注册入口已关闭。首次使用前在容器内创建用户：

```bash
docker exec -it <容器名> /app/createuser \
  -username admin -password 'change-me-1'
```

`-email` 可选，不填写时不保存邮箱。密码也可以放到
`CADENCE_CREATEUSER_PASSWORD` 环境变量里，避免出现在命令历史中。

创建完成后访问 `http://<服务器IP>:<端口>`，使用用户名和密码登录。
登录默认限流为每 5 分钟 10 次（按用户名 + IP），可通过
`CADENCE_LOGIN_RATE_LIMIT` 调整。

公网部署建议通过 1Panel 的 OpenResty 配置 HTTPS；应用会自动识别 HTTPS 并给会话 Cookie 加上 `Secure`。
