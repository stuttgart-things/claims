# [0.44.0](https://github.com/stuttgart-things/claims/compare/v0.43.4...v0.44.0) (2026-12-30)


### Features

* **orders:** know orders that wait for capacity, show names in the list ([#192](https://github.com/stuttgart-things/claims/issues/192)) ([8df5969](https://github.com/stuttgart-things/claims/commit/8df5969d28507c6c911f691c1fc677e70dabff4c))

## [0.43.4](https://github.com/stuttgart-things/claims/compare/v0.43.3...v0.43.4) (2026-12-28)


### Bug Fixes

* **orders:** watch does not end at Ready while a change is pending ([#191](https://github.com/stuttgart-things/claims/issues/191)) ([c0b2431](https://github.com/stuttgart-things/claims/commit/c0b24312fa1ac983250da2371903c5fef3b98c3e)), closes [stuttgart-things/stuttgart-things#5915](https://github.com/stuttgart-things/stuttgart-things/issues/5915)

## [0.43.3](https://github.com/stuttgart-things/claims/compare/v0.43.2...v0.43.3) (2026-12-24)


### Bug Fixes

* **mcp:** cancel_order takes no reason, dismiss_order names the tool to use instead ([#189](https://github.com/stuttgart-things/claims/issues/189)) ([75dc851](https://github.com/stuttgart-things/claims/commit/75dc851a08173eb9bffbeda4a43730cc11801e46)), closes [#183](https://github.com/stuttgart-things/claims/issues/183)

## [0.43.2](https://github.com/stuttgart-things/claims/compare/v0.43.1...v0.43.2) (2026-12-24)


### Bug Fixes

* **mcp:** a live status write no longer voids a confirmation, short confirmation lines ([#187](https://github.com/stuttgart-things/claims/issues/187)) ([da4b241](https://github.com/stuttgart-things/claims/commit/da4b241e30c0a27379126aa3cb376a8e84058428)), closes [#185](https://github.com/stuttgart-things/claims/issues/185) [#186](https://github.com/stuttgart-things/claims/issues/186) [#185](https://github.com/stuttgart-things/claims/issues/185) [#186](https://github.com/stuttgart-things/claims/issues/186)

## [0.43.1](https://github.com/stuttgart-things/claims/compare/v0.43.0...v0.43.1) (2026-12-23)


### Bug Fixes

* **mcp:** put the consequence first in the confirmations, ask for the teardown reason ([#182](https://github.com/stuttgart-things/claims/issues/182)) ([#184](https://github.com/stuttgart-things/claims/issues/184)) ([5512132](https://github.com/stuttgart-things/claims/commit/5512132e2df53ddb5b2771436409fd8248a6fef8))

# [0.43.0](https://github.com/stuttgart-things/claims/compare/v0.42.1...v0.43.0) (2026-12-23)


### Features

* **mcp:** cancel_order, teardown_order, dismiss_order ([#159](https://github.com/stuttgart-things/claims/issues/159)) ([#180](https://github.com/stuttgart-things/claims/issues/180)) ([18afe63](https://github.com/stuttgart-things/claims/commit/18afe63b813f851f9b46adede6afbb2707d074f9))

## [0.42.1](https://github.com/stuttgart-things/claims/compare/v0.42.0...v0.42.1) (2026-12-21)


### Bug Fixes

* **orders:** withdrawn change shows no resize run, change_order answers with the change PR ([#178](https://github.com/stuttgart-things/claims/issues/178)) ([811df93](https://github.com/stuttgart-things/claims/commit/811df9360679b612fb0bf8fc1f6143c88c1fd4b6)), closes [machinery-order-service#67](https://github.com/machinery-order-service/issues/67) [stuttgart-things/machinery-order-service#122](https://github.com/stuttgart-things/machinery-order-service/issues/122)

# [0.42.0](https://github.com/stuttgart-things/claims/compare/v0.41.0...v0.42.0) (2026-12-21)


### Features

* **orders:** reboot window of a VM resize (--reboot, change_order reboot) ([#177](https://github.com/stuttgart-things/claims/issues/177)) ([ca23979](https://github.com/stuttgart-things/claims/commit/ca23979105f9c24891ae0a3bff9543879c8c5051)), closes [#176](https://github.com/stuttgart-things/claims/issues/176) [machinery-order-service#119](https://github.com/machinery-order-service/issues/119) [MOS#119](https://github.com/MOS/issues/119)

# [0.41.0](https://github.com/stuttgart-things/claims/compare/v0.40.1...v0.41.0) (2026-12-21)


### Features

* **orders:** change an order (orders change, mcp change_order) ([#176](https://github.com/stuttgart-things/claims/issues/176)) ([d81a0f5](https://github.com/stuttgart-things/claims/commit/d81a0f51a3a9076d1e135da1694878afa640aef2)), closes [stuttgart-things/machinery-order-service#67](https://github.com/stuttgart-things/machinery-order-service/issues/67) [claim-machinery-api#207](https://github.com/claim-machinery-api/issues/207)

## [0.40.1](https://github.com/stuttgart-things/claims/compare/v0.40.0...v0.40.1) (2026-12-20)


### Bug Fixes

* **orders:** extend shows the new expiry ([#175](https://github.com/stuttgart-things/claims/issues/175)) ([38068e2](https://github.com/stuttgart-things/claims/commit/38068e2cd4c8cc7d51270adf48588be4261d14ab)), closes [stuttgart-things/machinery-order-service#117](https://github.com/stuttgart-things/machinery-order-service/issues/117)

# [0.40.0](https://github.com/stuttgart-things/claims/compare/v0.39.1...v0.40.0) (2026-12-20)


### Features

* **orders:** order lifetime: --lifetime, orders extend, expiry ([#173](https://github.com/stuttgart-things/claims/issues/173)) ([4336805](https://github.com/stuttgart-things/claims/commit/43368054a833e49406b0fb4b0fd90e198500d802))

## [0.39.1](https://github.com/stuttgart-things/claims/compare/v0.39.0...v0.39.1) (2026-12-20)


### Bug Fixes

* show a role profile's pattern (claim-machinery-api[#208](https://github.com/stuttgart-things/claims/issues/208)) ([#174](https://github.com/stuttgart-things/claims/issues/174)) ([14c42c0](https://github.com/stuttgart-things/claims/commit/14c42c0f687e5aaace52bbd63db19ed44842b2a1))

# [0.39.0](https://github.com/stuttgart-things/claims/compare/v0.38.0...v0.39.0) (2026-12-19)


### Features

* **mcp:** order after the person confirms, inbox tools ([#158](https://github.com/stuttgart-things/claims/issues/158)) ([#172](https://github.com/stuttgart-things/claims/issues/172)) ([84d92d9](https://github.com/stuttgart-things/claims/commit/84d92d96830cbd92ae432541e67d8198894075fc)), closes [#171](https://github.com/stuttgart-things/claims/issues/171) [#170](https://github.com/stuttgart-things/claims/issues/170) [#159](https://github.com/stuttgart-things/claims/issues/159) [#73](https://github.com/stuttgart-things/claims/issues/73)

# [0.38.0](https://github.com/stuttgart-things/claims/compare/v0.37.2...v0.38.0) (2026-12-19)


### Bug Fixes

* **order:** never send the parameters the order service sets ([#159](https://github.com/stuttgart-things/claims/issues/159)) ([#170](https://github.com/stuttgart-things/claims/issues/170)) ([4cc2d0f](https://github.com/stuttgart-things/claims/commit/4cc2d0fcbac8c929859f834fae0e31f2d9124632)), closes [#158](https://github.com/stuttgart-things/claims/issues/158)


### Features

* **mcp:** claims mcp, a read-only local MCP server ([#158](https://github.com/stuttgart-things/claims/issues/158)) ([#171](https://github.com/stuttgart-things/claims/issues/171)) ([2726a5a](https://github.com/stuttgart-things/claims/commit/2726a5a390ab8ef352104a158cdca054b934f482)), closes [#159](https://github.com/stuttgart-things/claims/issues/159)

## [0.37.2](https://github.com/stuttgart-things/claims/compare/v0.37.1...v0.37.2) (2026-12-19)


### Bug Fixes

* **order:** order service 403 hint, -p commas, target clusters in claims clusters ([#166](https://github.com/stuttgart-things/claims/issues/166), [#167](https://github.com/stuttgart-things/claims/issues/167), [#168](https://github.com/stuttgart-things/claims/issues/168)) ([#169](https://github.com/stuttgart-things/claims/issues/169)) ([7d89a18](https://github.com/stuttgart-things/claims/commit/7d89a18dae7a8d91d325bed96344653c17ae26c9)), closes [machinery-order-service#106](https://github.com/machinery-order-service/issues/106) [#83](https://github.com/stuttgart-things/claims/issues/83) [#141](https://github.com/stuttgart-things/claims/issues/141) [#141](https://github.com/stuttgart-things/claims/issues/141) [#141](https://github.com/stuttgart-things/claims/issues/141)

## [0.37.1](https://github.com/stuttgart-things/claims/compare/v0.37.0...v0.37.1) (2026-12-16)


### Bug Fixes

* **orders:** teardown output names the approval path (machinery-order-service[#101](https://github.com/stuttgart-things/claims/issues/101)) ([#165](https://github.com/stuttgart-things/claims/issues/165)) ([5afea8f](https://github.com/stuttgart-things/claims/commit/5afea8f2e373e5f375560486bfd263761fa36daa))

# [0.37.0](https://github.com/stuttgart-things/claims/compare/v0.36.0...v0.37.0) (2026-12-15)


### Features

* **orders:** pending/approve/reject name teardowns (machinery-order-service[#101](https://github.com/stuttgart-things/claims/issues/101)) ([#164](https://github.com/stuttgart-things/claims/issues/164)) ([b147c0d](https://github.com/stuttgart-things/claims/commit/b147c0d8536d2d0c88d8dc66dfda5fc9b1ac2cb1)), closes [stuttgart-things/machinery-order-service#103](https://github.com/stuttgart-things/machinery-order-service/issues/103)

# [0.36.0](https://github.com/stuttgart-things/claims/compare/v0.35.0...v0.36.0) (2026-12-15)


### Features

* **status:** show the usage text of a Ready order ([#157](https://github.com/stuttgart-things/claims/issues/157)) ([#163](https://github.com/stuttgart-things/claims/issues/163)) ([c8deed7](https://github.com/stuttgart-things/claims/commit/c8deed7b15e426dc3f1984186efaf3f336d2da6f))

# [0.35.0](https://github.com/stuttgart-things/claims/compare/v0.34.1...v0.35.0) (2026-12-14)


### Features

* **orders:** claims orders pending/approve/reject ([#152](https://github.com/stuttgart-things/claims/issues/152)) ([#162](https://github.com/stuttgart-things/claims/issues/162)) ([1edb24a](https://github.com/stuttgart-things/claims/commit/1edb24a403595e348d1f4162eb7628dfee4ff20c)), closes [stuttgart-things/sthings-backstage#328](https://github.com/stuttgart-things/sthings-backstage/issues/328) [#371](https://github.com/stuttgart-things/claims/issues/371) [stuttgart-things/machinery-order-service#65](https://github.com/stuttgart-things/machinery-order-service/issues/65) [#131](https://github.com/stuttgart-things/claims/issues/131) [stuttgart-things/stuttgart-things#5642](https://github.com/stuttgart-things/stuttgart-things/issues/5642)

## [0.34.1](https://github.com/stuttgart-things/claims/compare/v0.34.0...v0.34.1) (2026-12-05)


### Bug Fixes

* **secret:** no plaintext temp file in claims encrypt; run-keyed hashes in diff ([#151](https://github.com/stuttgart-things/claims/issues/151)) ([48800c2](https://github.com/stuttgart-things/claims/commit/48800c23a5d1ef3ebbbd503732edb9078dc58552)), closes [#139](https://github.com/stuttgart-things/claims/issues/139) [#122](https://github.com/stuttgart-things/claims/issues/122) [crossplane-configurations#572](https://github.com/crossplane-configurations/issues/572) [crossplane-configurations#572](https://github.com/crossplane-configurations/issues/572)

# [0.34.0](https://github.com/stuttgart-things/claims/compare/v0.33.0...v0.34.0) (2026-12-03)


### Features

* **status:** claims status - order overview and one order by ID or name ([#150](https://github.com/stuttgart-things/claims/issues/150)) ([1882ce4](https://github.com/stuttgart-things/claims/commit/1882ce495b278ff6dc52b0f2618c9dd6215d9127)), closes [#5117](https://github.com/stuttgart-things/claims/issues/5117) [#112](https://github.com/stuttgart-things/claims/issues/112)

# [0.33.0](https://github.com/stuttgart-things/claims/compare/v0.32.1...v0.33.0) (2026-12-02)


### Features

* **order:** templates and order from the order service's catalog, exit-code contract test ([#142](https://github.com/stuttgart-things/claims/issues/142)) ([#146](https://github.com/stuttgart-things/claims/issues/146)) ([2277150](https://github.com/stuttgart-things/claims/commit/2277150456a7170023603ff638a17d68da75e825)), closes [#141](https://github.com/stuttgart-things/claims/issues/141) [#5117](https://github.com/stuttgart-things/claims/issues/5117) [#5067](https://github.com/stuttgart-things/claims/issues/5067)

## [0.32.1](https://github.com/stuttgart-things/claims/compare/v0.32.0...v0.32.1) (2026-11-25)


### Bug Fixes

* **secret:** infer the recovery recipient from the per-lab rules only ([#140](https://github.com/stuttgart-things/claims/issues/140)) ([b974ab0](https://github.com/stuttgart-things/claims/commit/b974ab0e98ffdee1b6b5105e60d131c4b1b743f6))

# [0.32.0](https://github.com/stuttgart-things/claims/compare/v0.31.0...v0.32.0) (2026-11-25)


### Features

* **secret:** claims secret – SOPS in git as master, Vault at runtime ([#139](https://github.com/stuttgart-things/claims/issues/139)) ([978b33b](https://github.com/stuttgart-things/claims/commit/978b33b47b9095260ea1530748cf51980fe0f03c)), closes [#122](https://github.com/stuttgart-things/claims/issues/122)

# [0.31.0](https://github.com/stuttgart-things/claims/compare/v0.30.1...v0.31.0) (2026-11-23)


### Features

* **owner:** show the allowed owner values in templates and whoami ([#137](https://github.com/stuttgart-things/claims/issues/137)) ([fc77773](https://github.com/stuttgart-things/claims/commit/fc777734f9bb310d222617e59eafa9c5b91b808b)), closes [stuttgart-things/claim-machinery-api#147](https://github.com/stuttgart-things/claim-machinery-api/issues/147) [stuttgart-things/claim-machinery-api#148](https://github.com/stuttgart-things/claim-machinery-api/issues/148) [#148](https://github.com/stuttgart-things/claims/issues/148)

## [0.30.1](https://github.com/stuttgart-things/claims/compare/v0.30.0...v0.30.1) (2026-11-23)


### Bug Fixes

* **deps:** build with go1.27.4 and golang.org/x/net v0.63.0 ([#136](https://github.com/stuttgart-things/claims/issues/136)) ([4a3dad5](https://github.com/stuttgart-things/claims/commit/4a3dad51ce1900fe56409639a54473b6f9fbecd4))

# [0.30.0](https://github.com/stuttgart-things/claims/compare/v0.29.2...v0.30.0) (2026-11-22)


### Features

* **orders:** claims orders teardown, watch until Deleted, address readiness ([c75e872](https://github.com/stuttgart-things/claims/commit/c75e872973b2f4b1ef3b03993f87d20bd4b0557e)), closes [stuttgart-things/machinery-order-service#19](https://github.com/stuttgart-things/machinery-order-service/issues/19) [#112](https://github.com/stuttgart-things/claims/issues/112)

## [0.29.2](https://github.com/stuttgart-things/claims/compare/v0.29.1...v0.29.2) (2026-11-21)


### Bug Fixes

* **delete:** name --git-repo-url when main cannot be checked out ([#133](https://github.com/stuttgart-things/claims/issues/133)) ([3343970](https://github.com/stuttgart-things/claims/commit/33439703a4468d9dfa81e7107da4f9ce79071e24)), closes [stuttgart-things#4380](https://github.com/stuttgart-things/issues/4380) [4791/#4792](https://github.com/stuttgart-things/claims/issues/4792)

## [0.29.1](https://github.com/stuttgart-things/claims/compare/v0.29.0...v0.29.1) (2026-11-19)


### Bug Fixes

* **orders:** watch prints new messages, get shows conditions ([#130](https://github.com/stuttgart-things/claims/issues/130)) ([877abc3](https://github.com/stuttgart-things/claims/commit/877abc36893155da992aa19c927d3bbbfb0b3b25)), closes [machinery-order-service#18](https://github.com/machinery-order-service/issues/18)

# [0.29.0](https://github.com/stuttgart-things/claims/compare/v0.28.0...v0.29.0) (2026-11-19)


### Features

* **order:** --auto-merge, rules in claims clusters ([#129](https://github.com/stuttgart-things/claims/issues/129)) ([b011e4e](https://github.com/stuttgart-things/claims/commit/b011e4ee4a90cd6d5b6ac8569c24d2478db222d4)), closes [machinery-order-service#17](https://github.com/machinery-order-service/issues/17)

# [0.28.0](https://github.com/stuttgart-things/claims/compare/v0.27.0...v0.28.0) (2026-11-18)


### Features

* order through machinery-order-service (claims order, orders, templates, clusters) ([#127](https://github.com/stuttgart-things/claims/issues/127)) ([33f4680](https://github.com/stuttgart-things/claims/commit/33f46800f53bd4cdd2d7606cf275ab144880b13a)), closes [#126](https://github.com/stuttgart-things/claims/issues/126) [machinery-order-service#15](https://github.com/machinery-order-service/issues/15) [machinery-order-service#15](https://github.com/machinery-order-service/issues/15) [#125](https://github.com/stuttgart-things/claims/issues/125) [claim-machinery-api#145](https://github.com/claim-machinery-api/issues/145) [machinery-order-service#15](https://github.com/machinery-order-service/issues/15) [claim-machinery-api#145](https://github.com/claim-machinery-api/issues/145) [#124](https://github.com/stuttgart-things/claims/issues/124) [#125](https://github.com/stuttgart-things/claims/issues/125)

# [0.27.0](https://github.com/stuttgart-things/claims/compare/v0.26.0...v0.27.0) (2026-11-11)


### Features

* **render:** conditional interactive form (showWhen, enumWhen, field errors) ([#119](https://github.com/stuttgart-things/claims/issues/119)) ([8d895c0](https://github.com/stuttgart-things/claims/commit/8d895c09bf5483e940d2cdc278b3a45b58cd7b8d)), closes [claim-machinery-api#135](https://github.com/claim-machinery-api/issues/135) [#115](https://github.com/stuttgart-things/claims/issues/115)

# [0.26.0](https://github.com/stuttgart-things/claims/compare/v0.25.0...v0.26.0) (2026-11-11)


### Features

* **preflight:** named API endpoints, preflight checks and claims doctor ([#118](https://github.com/stuttgart-things/claims/issues/118)) ([7e457a6](https://github.com/stuttgart-things/claims/commit/7e457a672e84d479d52d500b4290425028795190)), closes [#114](https://github.com/stuttgart-things/claims/issues/114) [#116](https://github.com/stuttgart-things/claims/issues/116) [#116](https://github.com/stuttgart-things/claims/issues/116) [#114](https://github.com/stuttgart-things/claims/issues/114) [#116](https://github.com/stuttgart-things/claims/issues/116)

# [0.25.0](https://github.com/stuttgart-things/claims/compare/v0.24.0...v0.25.0) (2026-11-11)


### Features

* **merge:** merge an order/change/delete PR from the CLI (claims merge, --merge) ([#117](https://github.com/stuttgart-things/claims/issues/117)) ([143d7df](https://github.com/stuttgart-things/claims/commit/143d7dfe197a99d7b8026725933e113358e03b4f)), closes [#113](https://github.com/stuttgart-things/claims/issues/113)

# [0.24.0](https://github.com/stuttgart-things/claims/compare/v0.23.0...v0.24.0) (2026-11-07)


### Features

* **github:** talk to GitHub through go-github, the gh CLI is optional ([#110](https://github.com/stuttgart-things/claims/issues/110)) ([6191bbd](https://github.com/stuttgart-things/claims/commit/6191bbd4d8d639def3449825b8b0921737a9ecd4)), closes [#107](https://github.com/stuttgart-things/claims/issues/107)

# [0.23.0](https://github.com/stuttgart-things/claims/compare/v0.22.0...v0.23.0) (2026-11-07)


### Features

* **fleet:** read the fleet repository from GitHub without a checkout (change, list) ([#109](https://github.com/stuttgart-things/claims/issues/109)) ([8277f96](https://github.com/stuttgart-things/claims/commit/8277f96984c96a21c4480e39caa926049327d03c)), closes [#107](https://github.com/stuttgart-things/claims/issues/107) [#108](https://github.com/stuttgart-things/claims/issues/108)

# [0.22.0](https://github.com/stuttgart-things/claims/compare/v0.21.0...v0.22.0) (2026-11-06)


### Features

* **change:** --run-id / --retry to re-run a VM order's AnsibleRun via PR ([#106](https://github.com/stuttgart-things/claims/issues/106)) ([25ccbce](https://github.com/stuttgart-things/claims/commit/25ccbcebe36e83fb76bc5429daccc5ce365d9f08)), closes [crossplane-configurations#555](https://github.com/crossplane-configurations/issues/555) [dagger-#runner-labda1-vm-ansible](https://github.com/dagger-/issues/runner-labda1-vm-ansible) [#4366](https://github.com/stuttgart-things/claims/issues/4366)

# [0.21.0](https://github.com/stuttgart-things/claims/compare/v0.20.0...v0.21.0) (2026-11-06)


### Bug Fixes

* **release:** gate on tests, Conventional Commit PR titles, v-prefixed version ([#105](https://github.com/stuttgart-things/claims/issues/105)) ([0805bb8](https://github.com/stuttgart-things/claims/commit/0805bb8c745d9126187210c76883ab5629a6715d))


### Features

* **list:** --kind filter for the *-xrs claims ([#102](https://github.com/stuttgart-things/claims/issues/102)) ([d087c0a](https://github.com/stuttgart-things/claims/commit/d087c0a605103f8b7ef54648bede2045b9902335)), closes [#101](https://github.com/stuttgart-things/claims/issues/101)
* **render:** offer the source-path layout in the interactive flow ([#103](https://github.com/stuttgart-things/claims/issues/103)) ([1179a3d](https://github.com/stuttgart-things/claims/commit/1179a3d8e25b483e40b0fd15be96c43fad38a1a1)), closes [#101](https://github.com/stuttgart-things/claims/issues/101)

# [0.20.0](https://github.com/stuttgart-things/claims/compare/v0.19.0...v0.20.0) (2026-11-06)


### Features

* UX- und Bugfix-Runde (Version, list, Render-Flow, Help) ([#101](https://github.com/stuttgart-things/claims/issues/101)) ([77ffcf5](https://github.com/stuttgart-things/claims/commit/77ffcf581d44d8ce5cd9e93e6cf60baaf5d023b4))

# [0.19.0](https://github.com/stuttgart-things/claims/compare/v0.18.0...v0.19.0) (2026-11-04)


### Features

* **change:** claims change -- resize a VM claim via dispatch-change-claim.yaml ([#100](https://github.com/stuttgart-things/claims/issues/100)) ([7d3bb23](https://github.com/stuttgart-things/claims/commit/7d3bb23199fa8dc3af46ba6a9b4fee265cc66eba)), closes [#94](https://github.com/stuttgart-things/claims/issues/94)

# [0.18.0](https://github.com/stuttgart-things/claims/compare/v0.17.0...v0.18.0) (2026-11-04)


### Features

* **delete:** delete an XR in an *-xrs directory, file first (delete-claim/<name> PR) ([#99](https://github.com/stuttgart-things/claims/issues/99)) ([e203215](https://github.com/stuttgart-things/claims/commit/e2032150ed054febeeb7660a53b659c87eff9f0b)), closes [#93](https://github.com/stuttgart-things/claims/issues/93)

# [0.17.0](https://github.com/stuttgart-things/claims/compare/v0.16.0...v0.17.0) (2026-11-04)


### Features

* **auth:** claims login/logout/whoami -- ZITADEL device flow, cached per API URL ([#98](https://github.com/stuttgart-things/claims/issues/98)) ([ab98ea3](https://github.com/stuttgart-things/claims/commit/ab98ea390961e3f082c38cc1aeb53b6f88046123)), closes [#91](https://github.com/stuttgart-things/claims/issues/91)

# [0.16.0](https://github.com/stuttgart-things/claims/compare/v0.15.0...v0.16.0) (2026-11-04)


### Features

* optional bearer-token auth for claim-machinery-api ([#96](https://github.com/stuttgart-things/claims/issues/96)) ([2594d93](https://github.com/stuttgart-things/claims/commit/2594d9324a87a318578f4c1d5f017f7e5b414066)), closes [#90](https://github.com/stuttgart-things/claims/issues/90)

# [0.15.0](https://github.com/stuttgart-things/claims/compare/v0.14.3...v0.15.0) (2026-11-04)


### Features

* **render:** --layout source-path -- the order names its files ([#95](https://github.com/stuttgart-things/claims/issues/95)) ([6b151a6](https://github.com/stuttgart-things/claims/commit/6b151a6483f3c20b660bdd41968f15a87be7cf3d)), closes [#92](https://github.com/stuttgart-things/claims/issues/92)

## [0.14.3](https://github.com/stuttgart-things/claims/compare/v0.14.2...v0.14.3) (2026-10-24)


### Bug Fixes

* **deps:** update module github.com/go-git/go-git/v5 to v5.19.3 ([#85](https://github.com/stuttgart-things/claims/issues/85)) ([3569637](https://github.com/stuttgart-things/claims/commit/356963732c0fd7dd9d205012bcc77367619275be))
* **deps:** update module github.com/lucasb-eyer/go-colorful to v1.4.1 ([#84](https://github.com/stuttgart-things/claims/issues/84)) ([bd7eb7e](https://github.com/stuttgart-things/claims/commit/bd7eb7eaaa8e5997e64d5853fad4c64cd9646dd9))
* **deps:** update module github.com/mattn/go-isatty to v0.0.24 ([#86](https://github.com/stuttgart-things/claims/issues/86)) ([750bc36](https://github.com/stuttgart-things/claims/commit/750bc36384532675c4591d6a45986056bf930fef))

## [0.14.2](https://github.com/stuttgart-things/claims/compare/v0.14.1...v0.14.2) (2026-03-20)


### Bug Fixes

* use StringArrayVar for -p flag to preserve commas in values ([266dd30](https://github.com/stuttgart-things/claims/commit/266dd303a7f4ff824bfd1ef9af2e450417010b7d))

## [0.14.1](https://github.com/stuttgart-things/claims/compare/v0.14.0...v0.14.1) (2026-03-20)


### Bug Fixes

* resolve template default name for filename pattern ([e248d1d](https://github.com/stuttgart-things/claims/commit/e248d1d097259a4d5cd7d09e9b404751500a5e96))

# [0.14.0](https://github.com/stuttgart-things/claims/compare/v0.13.0...v0.14.0) (2026-03-19)


### Features

* random banner subtitles and multi-endpoint CLAIM_API_URL support ([4f6ed37](https://github.com/stuttgart-things/claims/commit/4f6ed379100031ea8957a798ec659ba931e4bbc8))

# [0.13.0](https://github.com/stuttgart-things/claims/compare/v0.12.1...v0.13.0) (2026-03-19)


### Bug Fixes

* resolve merge conflict in go.mod (take newer bubbletea version) ([c0da474](https://github.com/stuttgart-things/claims/commit/c0da474d24ab18e78e2ed39b11cd2a119d92e5c2))


### Features

* add animated intro banner with glitch effect and version display ([91266ab](https://github.com/stuttgart-things/claims/commit/91266ab2ce37d81e61b021b7765485f7a00f6e4c))
* add profile-based template selection and --file-mode=append option ([1c314b4](https://github.com/stuttgart-things/claims/commit/1c314b4c111f157e8054ac77fa61d2a79ece749c)), closes [#78](https://github.com/stuttgart-things/claims/issues/78)

## [0.12.1](https://github.com/stuttgart-things/claims/compare/v0.12.0...v0.12.1) (2026-03-15)


### Bug Fixes

* **deps:** update module github.com/charmbracelet/bubbletea to v1.3.10 ([#76](https://github.com/stuttgart-things/claims/issues/76)) ([a453fa6](https://github.com/stuttgart-things/claims/commit/a453fa62e91a28c3987afdaa348236a6cd87fa1c))

# [0.12.0](https://github.com/stuttgart-things/claims/compare/v0.11.0...v0.12.0) (2026-03-15)


### Features

* add animated intro banner with glitch effect and version display ([#75](https://github.com/stuttgart-things/claims/issues/75)) ([4ffbbc6](https://github.com/stuttgart-things/claims/commit/4ffbbc69c3fcc11fc5f9e898caf3c3f251142020))

# [0.11.0](https://github.com/stuttgart-things/claims/compare/v0.10.0...v0.11.0) (2026-03-14)


### Features

* add valueFrom support to Parameter type ([97b14bc](https://github.com/stuttgart-things/claims/commit/97b14bc7b53d5866ab7ecdd2f44763a58c50ee7a))

# [0.10.0](https://github.com/stuttgart-things/claims/compare/v0.9.0...v0.10.0) (2026-03-13)


### Features

* improve render secrets UX with upfront info, early collection, and combine option ([283117d](https://github.com/stuttgart-things/claims/commit/283117dc18d2bb39cfa3c4e4f2a12ebcf89d7eb3))

# [0.9.0](https://github.com/stuttgart-things/claims/compare/v0.8.0...v0.9.0) (2026-03-13)


### Features

* add interactive secret collection to render flow ([c126633](https://github.com/stuttgart-things/claims/commit/c126633a160cc6c2cf82d58a55b86f4be4678ec9))

# [0.8.0](https://github.com/stuttgart-things/claims/compare/v0.7.2...v0.8.0) (2026-03-13)


### Features

* support secrets[] in render for combined render + encrypt workflow ([aba9267](https://github.com/stuttgart-things/claims/commit/aba92677e1fbcf49d44358a040b9183cd9fc1495)), closes [#71](https://github.com/stuttgart-things/claims/issues/71)

## [0.7.2](https://github.com/stuttgart-things/claims/compare/v0.7.1...v0.7.2) (2026-03-03)


### Bug Fixes

* sync local checkout after semantic-release before GoReleaser ([0f6dcc3](https://github.com/stuttgart-things/claims/commit/0f6dcc3cfe36eece466e58d9e27bb5e885e754f5))

## [0.7.1](https://github.com/stuttgart-things/claims/compare/v0.7.0...v0.7.1) (2026-03-03)


### Bug Fixes

* use goreleaser-action directly for binary release ([c1d8d2d](https://github.com/stuttgart-things/claims/commit/c1d8d2d5112f79392c95595997a11f028287e9b5))

# [0.7.0](https://github.com/stuttgart-things/claims/compare/v0.6.0...v0.7.0) (2026-03-03)


### Bug Fixes

* **deps:** revert lipgloss to v1 and add CLAUDE.md ([b8737d3](https://github.com/stuttgart-things/claims/commit/b8737d3667aed4497f6e007aa8836c489b33505d))
* **deps:** update module github.com/charmbracelet/lipgloss to v2 ([#62](https://github.com/stuttgart-things/claims/issues/62)) ([bc4a799](https://github.com/stuttgart-things/claims/commit/bc4a79933584f0cc636c9108eb5f899f892ce2a7))
* **deps:** update module github.com/go-git/go-git/v5 to v5.17.0 ([#63](https://github.com/stuttgart-things/claims/issues/63)) ([89987ea](https://github.com/stuttgart-things/claims/commit/89987ead1275fb4d72df6b48fd83efe4f43c02e0))
* use setup-go + ko directly for container build ([ae9edb7](https://github.com/stuttgart-things/claims/commit/ae9edb7cadfc166672d923e047d2cf607ca0c615))


### Features

* add release, pages, and container image build workflows ([30ebc81](https://github.com/stuttgart-things/claims/commit/30ebc816a173c4beea0fe3366d03e8c628ff0141))

# [0.6.0](https://github.com/stuttgart-things/claims/compare/v0.5.0...v0.6.0) (2026-02-14)


### Bug Fixes

* **deps:** update module github.com/go-git/go-git/v5 to v5.16.5 ([7207fd3](https://github.com/stuttgart-things/claims/commit/7207fd31018e3ca9957830993c3520048041c6ff))


### Features

* add delete and list commands with registry and kustomize support ([fe69a4c](https://github.com/stuttgart-things/claims/commit/fe69a4cd6efce66a1d3fdd8bbab1fb564ee84747))
* add delete and list registry operations ([e357e74](https://github.com/stuttgart-things/claims/commit/e357e7404ab30fd7fc5b1e6b378c9045564610f3))
* add encrypt command for SOPS-encrypted Kubernetes Secrets ([#58](https://github.com/stuttgart-things/claims/issues/58)) ([ddc299e](https://github.com/stuttgart-things/claims/commit/ddc299e96be7a34607841a1f9102133e511c8b1e)), closes [#57](https://github.com/stuttgart-things/claims/issues/57)

# [0.5.0](https://github.com/stuttgart-things/claims/compare/v0.4.0...v0.5.0) (2026-02-05)


### Features

* feat/add-pvc ([6147d71](https://github.com/stuttgart-things/claims/commit/6147d71cbe5a2d9f473e85e35725ab12860cc99a))
* feat/add-pvc ([5bd492c](https://github.com/stuttgart-things/claims/commit/5bd492cfa80cbeea1bfe2990b23c0767ae931ea4))

# [0.4.0](https://github.com/stuttgart-things/claims/compare/v0.3.2...v0.4.0) (2026-02-04)


### Features

* add multiselect parameter support for claim templates ([6258c3b](https://github.com/stuttgart-things/claims/commit/6258c3b00ec56b99bcdedbf9d116b8474ecaa64f)), closes [#42](https://github.com/stuttgart-things/claims/issues/42)
* feat/add-api-dagger-call ([72a598d](https://github.com/stuttgart-things/claims/commit/72a598db6534f4cb2f568c571d4a2b4496abe7c2))
* feat/add-api-dagger-call ([237282f](https://github.com/stuttgart-things/claims/commit/237282fa477d4b1944ba3059fcda0eb298aa1f5a))
* feat/add-release ([08312ea](https://github.com/stuttgart-things/claims/commit/08312ea53fec829228b75973c2045910e8016be0))

## [0.3.2](https://github.com/stuttgart-things/claims/compare/v0.3.1...v0.3.2) (2026-02-03)


### Bug Fixes

* fix/fix-claude-release ([8d3e000](https://github.com/stuttgart-things/claims/commit/8d3e0008d773c9ba03b040e953e424173e684d46))

## [0.3.1](https://github.com/stuttgart-things/claims/compare/v0.3.0...v0.3.1) (2026-02-03)


### Bug Fixes

* fix/goreleaser-claude-config ([9c9439b](https://github.com/stuttgart-things/claims/commit/9c9439bacac71aac3f32f2a9df39e868d41d4ef6))

# [0.3.0](https://github.com/stuttgart-things/claims/compare/v0.2.0...v0.3.0) (2026-02-03)


### Features

* fix/update-releaser-config ([2ce3d51](https://github.com/stuttgart-things/claims/commit/2ce3d518ead50454798260899fba1e6db59d7401))

# [0.2.0](https://github.com/stuttgart-things/claims/compare/v0.1.0...v0.2.0) (2026-02-03)


### Bug Fixes

* push only the current branch instead of all local branches ([7fbe840](https://github.com/stuttgart-things/claims/commit/7fbe840e2e809601cb418b14b7a44909a03227a7))


### Features

* add comprehensive tests and examples ([3e4fc68](https://github.com/stuttgart-things/claims/commit/3e4fc685f6ed765c0e529f961337ffa02e5ec8f9))
* add gitops integration for commit and push workflows ([dd4b353](https://github.com/stuttgart-things/claims/commit/dd4b353beb0d8d372910ad1f8e209f0ddd5c95cb)), closes [#20](https://github.com/stuttgart-things/claims/issues/20)
* add gitops integration for commit and push workflows ([de6eb3d](https://github.com/stuttgart-things/claims/commit/de6eb3d9518ad569ee4de949df3868a5b70b1d45)), closes [#20](https://github.com/stuttgart-things/claims/issues/20)
* add multi-template support for batch rendering ([4334d55](https://github.com/stuttgart-things/claims/commit/4334d5575d11580fdc9513676e9107e216ea1144)), closes [#17](https://github.com/stuttgart-things/claims/issues/17)
* add non-interactive mode for CI/CD automation ([88d4a2b](https://github.com/stuttgart-things/claims/commit/88d4a2b430292a46ce55689dbe05efd5fd076a0c)), closes [#19](https://github.com/stuttgart-things/claims/issues/19)
* add output control - custom directory & file organization ([dd1db77](https://github.com/stuttgart-things/claims/commit/dd1db77f7c09546f1312fa5f7e4303cbaac6e63b)), closes [#16](https://github.com/stuttgart-things/claims/issues/16)
* add pull request support with labels ([369a30c](https://github.com/stuttgart-things/claims/commit/369a30cf202cdcd9a8db447f3aad9ab7c2cc86c1)), closes [#21](https://github.com/stuttgart-things/claims/issues/21)
* add review step for preview before saving ([41a99b7](https://github.com/stuttgart-things/claims/commit/41a99b71f11e68fd04f72e396d82be0160f51cd1)), closes [#18](https://github.com/stuttgart-things/claims/issues/18)
* feat/add-implementation-plan ([db8f9a1](https://github.com/stuttgart-things/claims/commit/db8f9a18212f8e2586766a2a81734f8248facd21))
* feat/update-release ([3fb8b34](https://github.com/stuttgart-things/claims/commit/3fb8b34862ecd521ef6302c1565c4a9fd5e831dd))
* feat/update-release-logic ([9998fa2](https://github.com/stuttgart-things/claims/commit/9998fa2a342aa42ed92b1cbc43e0587e9f20be18))
* main ([38ed55c](https://github.com/stuttgart-things/claims/commit/38ed55c4e9259ffd3b9cdb17add80aa3b48a498e))

# [0.1.0](https://github.com/stuttgart-things/claims/compare/v0.0.1...v0.1.0) (2026-02-01)


### Features

* feat/add-release-task ([ec0b8ee](https://github.com/stuttgart-things/claims/commit/ec0b8ee197284aeead3ccb8cd1f8f30d93719764))
* feat/update-readme ([d3874ce](https://github.com/stuttgart-things/claims/commit/d3874ce64c171837518a5c1c5a7e182c3d12511d))
* feat/update-sem-release ([e242445](https://github.com/stuttgart-things/claims/commit/e24244581f567f5db0cff48232e67e114d07ef37))
* fix/release ([0995fd6](https://github.com/stuttgart-things/claims/commit/0995fd63e16541e063436addf00bd7d765a4fbc6))
* main ([e985f7d](https://github.com/stuttgart-things/claims/commit/e985f7d06e4d2b92f19d05ce95fd1e7b1688f264))

# [0.1.0](https://github.com/stuttgart-things/claims/compare/v0.0.1...v0.1.0) (2026-02-01)


### Features

* feat/add-release-task ([ec0b8ee](https://github.com/stuttgart-things/claims/commit/ec0b8ee197284aeead3ccb8cd1f8f30d93719764))
* feat/update-readme ([d3874ce](https://github.com/stuttgart-things/claims/commit/d3874ce64c171837518a5c1c5a7e182c3d12511d))
* feat/update-sem-release ([e242445](https://github.com/stuttgart-things/claims/commit/e24244581f567f5db0cff48232e67e114d07ef37))
* main ([e985f7d](https://github.com/stuttgart-things/claims/commit/e985f7d06e4d2b92f19d05ce95fd1e7b1688f264))

# [0.1.0](https://github.com/stuttgart-things/claims/compare/v0.0.1...v0.1.0) (2026-02-01)


### Features

* feat/add-release-task ([ec0b8ee](https://github.com/stuttgart-things/claims/commit/ec0b8ee197284aeead3ccb8cd1f8f30d93719764))
* main ([e985f7d](https://github.com/stuttgart-things/claims/commit/e985f7d06e4d2b92f19d05ce95fd1e7b1688f264))
* main ([9c86bd6](https://github.com/stuttgart-things/claims/commit/9c86bd6716b1c47e289e2368730c1b3eb6937529))
