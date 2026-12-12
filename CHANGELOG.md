# Changelog

## [0.2.0](https://github.com/Morraban-Grid/aion-grid/compare/v0.1.0...v0.2.0) (2026-12-12)


### Features

* **api:** add the api contract, problem details and cursor pagination (009) ([#12](https://github.com/Morraban-Grid/aion-grid/issues/12)) ([fd8a0e6](https://github.com/Morraban-Grid/aion-grid/commit/fd8a0e6bd210cc86c194745adfc78bfe50e26bc1))
* **db:** add migrations, initial schema and sqlc setup (008) ([#11](https://github.com/Morraban-Grid/aion-grid/issues/11)) ([20092a7](https://github.com/Morraban-Grid/aion-grid/commit/20092a7069c3057a225c589b9ed6be0e941c7c86))
* **deploy:** add the Dockerfile and scan the image in CI (016) ([#19](https://github.com/Morraban-Grid/aion-grid/issues/19)) ([222c15d](https://github.com/Morraban-Grid/aion-grid/commit/222c15d550e57390ac26a143be4c66c782175ac4))
* **execution:** add the Broker port and its Asynq adapter (017) ([#20](https://github.com/Morraban-Grid/aion-grid/issues/20)) ([0b9ea03](https://github.com/Morraban-Grid/aion-grid/commit/0b9ea03aa5fe8d60ab6655246b8d02f1a956ff38))
* **execution:** add the chaos.run handler (021) ([#24](https://github.com/Morraban-Grid/aion-grid/issues/24)) ([f77e44b](https://github.com/Morraban-Grid/aion-grid/commit/f77e44b7947365c6b28764f40e8764834158e3c1))
* **execution:** add the email.send handler (022) ([#25](https://github.com/Morraban-Grid/aion-grid/issues/25)) ([b88b18a](https://github.com/Morraban-Grid/aion-grid/commit/b88b18a1bb8a72b97473f4db8fba9c9f6c7cbb56))
* **execution:** add the report.pdf handler (023) ([#26](https://github.com/Morraban-Grid/aion-grid/issues/26)) ([a984a53](https://github.com/Morraban-Grid/aion-grid/commit/a984a53b9d40f173d49adf25400f608ce31ea610))
* **execution:** add the SeaweedFS object storage adapter (020) ([#23](https://github.com/Morraban-Grid/aion-grid/issues/23)) ([3619632](https://github.com/Morraban-Grid/aion-grid/commit/361963253d26eb51848a99a003f1027d8cb42ce7))
* **execution:** run the Go tasks in the worker role (019) ([#22](https://github.com/Morraban-Grid/aion-grid/issues/22)) ([1229f52](https://github.com/Morraban-Grid/aion-grid/commit/1229f52f5a3994c50fdbb07687fe06cf09bee8ed))
* **identity:** verify Hydra access tokens (014) ([#17](https://github.com/Morraban-Grid/aion-grid/issues/17)) ([c0e5d5c](https://github.com/Morraban-Grid/aion-grid/commit/c0e5d5c42a8bcf8e83d0d86bc41125830320c90e))
* **platform:** add role subcommands and health endpoints (007) ([#9](https://github.com/Morraban-Grid/aion-grid/issues/9)) ([bf08f3c](https://github.com/Morraban-Grid/aion-grid/commit/bf08f3ccc08e4571539f0a8e1dc270d866c2eb74))
* **platform:** limit the requests of each client (015) ([#18](https://github.com/Morraban-Grid/aion-grid/issues/18)) ([a1f9862](https://github.com/Morraban-Grid/aion-grid/commit/a1f9862a187bf04a553d8bf5f6c3d5706f7b6559))
* **tasks:** add task submission with outbox and idempotency (012) ([#15](https://github.com/Morraban-Grid/aion-grid/issues/15)) ([55d145e](https://github.com/Morraban-Grid/aion-grid/commit/55d145e86788c3e0c32ecf36356cdd2353f58ea7))
* **tasks:** add the task entity and state machine (010) ([#13](https://github.com/Morraban-Grid/aion-grid/issues/13)) ([01918d2](https://github.com/Morraban-Grid/aion-grid/commit/01918d29ba133d967c80d0fce46a31c6ab1debee))
* **tasks:** add the task queries (013) ([#16](https://github.com/Morraban-Grid/aion-grid/issues/16)) ([e556d52](https://github.com/Morraban-Grid/aion-grid/commit/e556d52edf613d24e41bf01c7a043d48c03764e8))
* **tasks:** add the task type registry and its endpoint (011) ([#14](https://github.com/Morraban-Grid/aion-grid/issues/14)) ([214c8c8](https://github.com/Morraban-Grid/aion-grid/commit/214c8c8e4fdd17e16944c4e001e72ed720b5a6e6))
* **tasks:** publish the tasks of the outbox (018) ([#21](https://github.com/Morraban-Grid/aion-grid/issues/21)) ([8250532](https://github.com/Morraban-Grid/aion-grid/commit/8250532c15259094d87139adb02a1e1418846105))
* **tasks:** release the delayed tasks when their time comes (024) ([#27](https://github.com/Morraban-Grid/aion-grid/issues/27)) ([f5b195c](https://github.com/Morraban-Grid/aion-grid/commit/f5b195c22be814fa04a7c009f507acb4c3999130))

## 0.1.0 (2026-12-04)


### Features

* **shared:** add shared kernel (006) ([#7](https://github.com/Morraban-Grid/aion-grid/issues/7)) ([3cd8025](https://github.com/Morraban-Grid/aion-grid/commit/3cd80254f88ede77e8d200d03be46269b01a423e))
