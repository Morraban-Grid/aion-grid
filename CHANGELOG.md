# Changelog

## [1.0.0](https://github.com/Morraban-Grid/aion-grid/compare/v0.1.0...v1.0.0) (2026-12-21)


### Features

* **api:** add the api contract, problem details and cursor pagination (009) ([#12](https://github.com/Morraban-Grid/aion-grid/issues/12)) ([fd8a0e6](https://github.com/Morraban-Grid/aion-grid/commit/fd8a0e6bd210cc86c194745adfc78bfe50e26bc1))
* **audit:** add the audit log API and the daily retention job (032) ([#36](https://github.com/Morraban-Grid/aion-grid/issues/36)) ([83eef90](https://github.com/Morraban-Grid/aion-grid/commit/83eef9089c736b064c7b1f267ad4ccf168e35675))
* **db:** add migrations, initial schema and sqlc setup (008) ([#11](https://github.com/Morraban-Grid/aion-grid/issues/11)) ([20092a7](https://github.com/Morraban-Grid/aion-grid/commit/20092a7069c3057a225c589b9ed6be0e941c7c86))
* **deploy:** add the Dockerfile and scan the image in CI (016) ([#19](https://github.com/Morraban-Grid/aion-grid/issues/19)) ([222c15d](https://github.com/Morraban-Grid/aion-grid/commit/222c15d550e57390ac26a143be4c66c782175ac4))
* **deploy:** start the whole system with make up (063) ([#51](https://github.com/Morraban-Grid/aion-grid/issues/51)) ([fd8a993](https://github.com/Morraban-Grid/aion-grid/commit/fd8a993d5147bcf8614447339cf9e8721fdb70e4))
* **execution:** add queue pause/resume and the stats of queues and workers (033) ([#38](https://github.com/Morraban-Grid/aion-grid/issues/38)) ([32c44a7](https://github.com/Morraban-Grid/aion-grid/commit/32c44a7c6c8925dc795ae797959c09655a1689db))
* **execution:** add the aion gateway role for the python workers (036) ([#41](https://github.com/Morraban-Grid/aion-grid/issues/41)) ([f1d19c4](https://github.com/Morraban-Grid/aion-grid/commit/f1d19c4f27208073ce1d3fb272a35662078041a1))
* **execution:** add the Broker port and its Asynq adapter (017) ([#20](https://github.com/Morraban-Grid/aion-grid/issues/20)) ([0b9ea03](https://github.com/Morraban-Grid/aion-grid/commit/0b9ea03aa5fe8d60ab6655246b8d02f1a956ff38))
* **execution:** add the chaos.run handler (021) ([#24](https://github.com/Morraban-Grid/aion-grid/issues/24)) ([f77e44b](https://github.com/Morraban-Grid/aion-grid/commit/f77e44b7947365c6b28764f40e8764834158e3c1))
* **execution:** add the email.send handler (022) ([#25](https://github.com/Morraban-Grid/aion-grid/issues/25)) ([b88b18a](https://github.com/Morraban-Grid/aion-grid/commit/b88b18a1bb8a72b97473f4db8fba9c9f6c7cbb56))
* **execution:** add the python worker sdk and its image (037) ([#42](https://github.com/Morraban-Grid/aion-grid/issues/42)) ([fc786c6](https://github.com/Morraban-Grid/aion-grid/commit/fc786c6e60de97ce73f202d3f410873b35aa1a76))
* **execution:** add the report.pdf handler (023) ([#26](https://github.com/Morraban-Grid/aion-grid/issues/26)) ([a984a53](https://github.com/Morraban-Grid/aion-grid/commit/a984a53b9d40f173d49adf25400f608ce31ea610))
* **execution:** add the SeaweedFS object storage adapter (020) ([#23](https://github.com/Morraban-Grid/aion-grid/issues/23)) ([3619632](https://github.com/Morraban-Grid/aion-grid/commit/361963253d26eb51848a99a003f1027d8cb42ce7))
* **execution:** add the worker contract with buf and its generated Go and Python code (035) ([#40](https://github.com/Morraban-Grid/aion-grid/issues/40)) ([6154a5f](https://github.com/Morraban-Grid/aion-grid/commit/6154a5fa6c5451a10c1b5e4160466b5b37f8ecbc))
* **execution:** bound the stop of a worker by the grace period (030) ([#33](https://github.com/Morraban-Grid/aion-grid/issues/33)) ([7759f8d](https://github.com/Morraban-Grid/aion-grid/commit/7759f8dc2c7fb31d3afe82b40945d03f3fe12d8b))
* **execution:** record the outcome timeout for attempts that run out of time (026) ([#29](https://github.com/Morraban-Grid/aion-grid/issues/29)) ([04b2e2d](https://github.com/Morraban-Grid/aion-grid/commit/04b2e2d4886f8e66f7456772dcce85674e869efd))
* **execution:** register workers, send heartbeats and mark the lost ones (029) ([#32](https://github.com/Morraban-Grid/aion-grid/issues/32)) ([5346c55](https://github.com/Morraban-Grid/aion-grid/commit/5346c553ed90b64b89049e688da8507393239914))
* **execution:** retry with exponential backoff and full jitter (025) ([#28](https://github.com/Morraban-Grid/aion-grid/issues/28)) ([9f7c08d](https://github.com/Morraban-Grid/aion-grid/commit/9f7c08d804b058ba8f54f93e9a6561fbb2ce20ab))
* **execution:** run the Go tasks in the worker role (019) ([#22](https://github.com/Morraban-Grid/aion-grid/issues/22)) ([1229f52](https://github.com/Morraban-Grid/aion-grid/commit/1229f52f5a3994c50fdbb07687fe06cf09bee8ed))
* **identity:** add login, consent and logout with hydra (041) ([#46](https://github.com/Morraban-Grid/aion-grid/issues/46)) ([57bb7c4](https://github.com/Morraban-Grid/aion-grid/commit/57bb7c462ad6f4436241ea2f8b070b6a54270a36))
* **identity:** add the dashboard users and aion admin create (040) ([#45](https://github.com/Morraban-Grid/aion-grid/issues/45)) ([c233036](https://github.com/Morraban-Grid/aion-grid/commit/c2330367ff2253b5875a0802c33c61296402eae9))
* **identity:** verify Hydra access tokens (014) ([#17](https://github.com/Morraban-Grid/aion-grid/issues/17)) ([c0e5d5c](https://github.com/Morraban-Grid/aion-grid/commit/c0e5d5c42a8bcf8e83d0d86bc41125830320c90e))
* **platform:** add real-time events with Redis pub/sub and SSE (034) ([#39](https://github.com/Morraban-Grid/aion-grid/issues/39)) ([a51469b](https://github.com/Morraban-Grid/aion-grid/commit/a51469b5fddc52c51b31c7e0e75f8782f43b01ff))
* **platform:** add role subcommands and health endpoints (007) ([#9](https://github.com/Morraban-Grid/aion-grid/issues/9)) ([bf08f3c](https://github.com/Morraban-Grid/aion-grid/commit/bf08f3ccc08e4571539f0a8e1dc270d866c2eb74))
* **platform:** limit the requests of each client (015) ([#18](https://github.com/Morraban-Grid/aion-grid/issues/18)) ([a1f9862](https://github.com/Morraban-Grid/aion-grid/commit/a1f9862a187bf04a553d8bf5f6c3d5706f7b6559))
* **platform:** metrics and a Grafana dashboard (051) ([#52](https://github.com/Morraban-Grid/aion-grid/issues/52)) ([2c3ea25](https://github.com/Morraban-Grid/aion-grid/commit/2c3ea2505cee2de811dbb24758d0fc35a897bdfc))
* **scheduling:** add cron schedules with a leader-elected scheduler (031) ([#34](https://github.com/Morraban-Grid/aion-grid/issues/34)) ([114e3a8](https://github.com/Morraban-Grid/aion-grid/commit/114e3a8ad2e58e975d73fbcb8d4ecb4d8618cd13))
* **tasks:** add task submission with outbox and idempotency (012) ([#15](https://github.com/Morraban-Grid/aion-grid/issues/15)) ([55d145e](https://github.com/Morraban-Grid/aion-grid/commit/55d145e86788c3e0c32ecf36356cdd2353f58ea7))
* **tasks:** add the csv.process task type and its python handler (038) ([#43](https://github.com/Morraban-Grid/aion-grid/issues/43)) ([3ec9430](https://github.com/Morraban-Grid/aion-grid/commit/3ec94304a9ae656ab041405cbe73ac0c8a23c4a4))
* **tasks:** add the dead letter queue API (027) ([#30](https://github.com/Morraban-Grid/aion-grid/issues/30)) ([64bb98b](https://github.com/Morraban-Grid/aion-grid/commit/64bb98b1e4e6489d0897318b80b3b3ce6dd0f2f9))
* **tasks:** add the image.resize task type and its python handler (039) ([#44](https://github.com/Morraban-Grid/aion-grid/issues/44)) ([4bea634](https://github.com/Morraban-Grid/aion-grid/commit/4bea634b808d14ffb55b9af40c0db2a89f21497d))
* **tasks:** add the task entity and state machine (010) ([#13](https://github.com/Morraban-Grid/aion-grid/issues/13)) ([01918d2](https://github.com/Morraban-Grid/aion-grid/commit/01918d29ba133d967c80d0fce46a31c6ab1debee))
* **tasks:** add the task queries (013) ([#16](https://github.com/Morraban-Grid/aion-grid/issues/16)) ([e556d52](https://github.com/Morraban-Grid/aion-grid/commit/e556d52edf613d24e41bf01c7a043d48c03764e8))
* **tasks:** add the task type registry and its endpoint (011) ([#14](https://github.com/Morraban-Grid/aion-grid/issues/14)) ([214c8c8](https://github.com/Morraban-Grid/aion-grid/commit/214c8c8e4fdd17e16944c4e001e72ed720b5a6e6))
* **tasks:** cancel tasks, waiting or running (028) ([#31](https://github.com/Morraban-Grid/aion-grid/issues/31)) ([2518b20](https://github.com/Morraban-Grid/aion-grid/commit/2518b20294a5657fa9faff26d8e06d48ad986a32))
* **tasks:** publish the tasks of the outbox (018) ([#21](https://github.com/Morraban-Grid/aion-grid/issues/21)) ([8250532](https://github.com/Morraban-Grid/aion-grid/commit/8250532c15259094d87139adb02a1e1418846105))
* **tasks:** release the delayed tasks when their time comes (024) ([#27](https://github.com/Morraban-Grid/aion-grid/issues/27)) ([f5b195c](https://github.com/Morraban-Grid/aion-grid/commit/f5b195c22be814fa04a7c009f507acb4c3999130))
* **web:** add the login, consent and logout screens (043) ([#48](https://github.com/Morraban-Grid/aion-grid/issues/48)) ([f6309d5](https://github.com/Morraban-Grid/aion-grid/commit/f6309d5c8531fc7efb61d4e9721e35f31e8e2fc5))
* **web:** add the tasks and queues screens with live updates (045) ([#49](https://github.com/Morraban-Grid/aion-grid/issues/49)) ([d02806a](https://github.com/Morraban-Grid/aion-grid/commit/d02806a4b860525b364d99df9ebd5c5c9cbad6e2))
* **web:** add the web skeleton, its image and one origin (042) ([#47](https://github.com/Morraban-Grid/aion-grid/issues/47)) ([647b498](https://github.com/Morraban-Grid/aion-grid/commit/647b498168d15aecc0af2fa0fdf43ef101099d0e))


### Bug Fixes

* **scheduling:** answer 422 to names and payloads that PostgreSQL cannot store ([#37](https://github.com/Morraban-Grid/aion-grid/issues/37)) ([a598bb0](https://github.com/Morraban-Grid/aion-grid/commit/a598bb0719032198fae5926dae1b9d7afdcebff9))
* **tasks:** refuse empty and null identifiers in the DLQ selection ([#50](https://github.com/Morraban-Grid/aion-grid/issues/50)) ([86b3591](https://github.com/Morraban-Grid/aion-grid/commit/86b3591b1e7c381bd5633fc516c7953a3653c3b0))

## 0.1.0 (2026-12-04)


### Features

* **shared:** add shared kernel (006) ([#7](https://github.com/Morraban-Grid/aion-grid/issues/7)) ([3cd8025](https://github.com/Morraban-Grid/aion-grid/commit/3cd80254f88ede77e8d200d03be46269b01a423e))
