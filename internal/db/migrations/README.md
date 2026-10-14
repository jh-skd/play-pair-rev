# 数据库迁移源

此目录的 goose SQL 迁移是数据库结构的唯一权威来源，sqlc 直接读取它们。
当前没有业务表，也没有待执行的迁移。

新增迁移使用递增且唯一的 `<version>_<name>.sql` 文件名，并同时提供
`-- +goose Up` 和 `-- +goose Down`。修改后运行 `make generate` 和
`make test-integration`；已交付的迁移不再修改。
