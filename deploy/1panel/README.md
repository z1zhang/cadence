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

- **HTTP 端口**：应用对外监听的端口，默认 `9004`
- **加密主密钥**：格式为 base64 编码的 32 字节密钥，生成命令：

  ```bash
  openssl rand -base64 32
  ```

  用于加密数据源凭据，请妥善保存；丢失后已保存的密钥无法解密。
- **安全会话 Cookie**：通过 HTTPS 域名访问时选择 `true`；直接使用 `http://IP:端口` 访问时选择 `false`，否则浏览器不会发送登录 Cookie。
- **数据库服务**：选择已部署的 PostgreSQL 实例，1Panel 会自动创建数据库、用户和密码。

## 数据库初始化

镜像启动时会自动执行唯一初始化脚本 `db/migrations/0001_init.up.sql`，无需手工导入 SQL。

如果希望先把数据库初始化好，也可以在 1Panel 的 PostgreSQL 中直接导入同一个文件。文件末尾会写入 `schema_migrations` 版本标记，因此容器启动时不会重复建表。

## 访问

安装完成后访问 `http://<服务器IP>:<端口>`，首次使用请先注册账号；注册会自动创建个人工作区。

公网部署建议通过 1Panel 的 OpenResty 配置 HTTPS，并把「安全会话 Cookie」设为 `true`。
