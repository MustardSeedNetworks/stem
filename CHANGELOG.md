# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/), and this project adheres to
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.58.0](https://github.com/MustardSeedNetworks/stem/compare/v0.57.0...v0.58.0) (2027-01-02)


### ⚠ BREAKING CHANGES

* **backup:** stem restore refuses backups made by earlier versions. A stored run has no `limitMarks` any more.
* **data:** Stem does not use the runs, campaigns, pairings, link speeds and reflector settings of earlier versions. The upgrade note names the steps.
* **update:** start an update only if it can be undone, and take roots 0.80.0 ([#2790](https://github.com/MustardSeedNetworks/stem/issues/2790))
* **api:** /api/v1/events answers 404. Read /api/v1/stats and /api/v1/reflector/stats instead.
* drop code that only serves files and settings of earlier versions ([#2755](https://github.com/MustardSeedNetworks/stem/issues/2755))
* **update:** keep the service on its own data directory and take roots 0.79.0 ([#2748](https://github.com/MustardSeedNetworks/stem/issues/2748))

### Features

* **api:** connect the reflector's own stream to paired sessions ([#2808](https://github.com/MustardSeedNetworks/stem/issues/2808)) ([4272612](https://github.com/MustardSeedNetworks/stem/commit/42726122482340997439b63b29b33448f20f24c6))
* **api:** hold the reflector's own stream to its session ([#2806](https://github.com/MustardSeedNetworks/stem/issues/2806)) ([fd6d518](https://github.com/MustardSeedNetworks/stem/commit/fd6d518c66e111e179493fc47cebd58f52a23601))
* **api:** offer the two-way test with its settings, report and help ([#2819](https://github.com/MustardSeedNetworks/stem/issues/2819)) ([7ab794f](https://github.com/MustardSeedNetworks/stem/commit/7ab794f3185bea32fd3ebf55f9789cca3dfc2278))
* **backup:** number backups, and name what they cannot hold ([#2833](https://github.com/MustardSeedNetworks/stem/issues/2833)) ([8e0a7c0](https://github.com/MustardSeedNetworks/stem/commit/8e0a7c0ed567c7c5e98696a2ef307d67f63b57ab))
* **certify:** run the two-way test in a paired session ([#2809](https://github.com/MustardSeedNetworks/stem/issues/2809)) ([fe6e2c5](https://github.com/MustardSeedNetworks/stem/commit/fe6e2c56c6c1072cfba87a3a9030c8ece4f9fd68)), closes [#2813](https://github.com/MustardSeedNetworks/stem/issues/2813)
* **cli:** say why the service stopped ([#2818](https://github.com/MustardSeedNetworks/stem/issues/2818)) ([ec8fcc3](https://github.com/MustardSeedNetworks/stem/commit/ec8fcc3e6c030a32984656dae705ba97950a9e79))
* **data:** number the files Stem keeps and refuse a later version's ([#2831](https://github.com/MustardSeedNetworks/stem/issues/2831)) ([9d5afc8](https://github.com/MustardSeedNetworks/stem/commit/9d5afc8744d91e6a601244110ce0d82b450e2ac7))
* **dataplane:** count changed bits and lost frames apart ([#2785](https://github.com/MustardSeedNetworks/stem/issues/2785)) ([3eddfb5](https://github.com/MustardSeedNetworks/stem/commit/3eddfb55946375bd5ebc74ae960f4ae0ac277f5b))
* **dataplane:** count wrong checksums for data integrity ([#2799](https://github.com/MustardSeedNetworks/stem/issues/2799)) ([45e9385](https://github.com/MustardSeedNetworks/stem/commit/45e938529c5a35d63d049723797200e1f0a4a34e))
* **dataplane:** give each Y.1564 service its own VLAN, DSCP and address ([#2791](https://github.com/MustardSeedNetworks/stem/issues/2791)) ([9b4127e](https://github.com/MustardSeedNetworks/stem/commit/9b4127ea57e2e02f9baefbf075a7171a46ff030e))
* **dataplane:** load both directions of a link at once ([#2792](https://github.com/MustardSeedNetworks/stem/issues/2792)) ([4c6feec](https://github.com/MustardSeedNetworks/stem/commit/4c6feec78c977f178a8f69cb42dcf426f3aa3f5c))
* **dataplane:** run the far end of a two-way trial ([#2801](https://github.com/MustardSeedNetworks/stem/issues/2801)) ([fd9699f](https://github.com/MustardSeedNetworks/stem/commit/fd9699f2a367ece21b09dc41cd86dfb0e0d09f72))
* **dataplane:** send up to eight Y.1564 services at once ([#2741](https://github.com/MustardSeedNetworks/stem/issues/2741)) ([15e1e09](https://github.com/MustardSeedNetworks/stem/commit/15e1e09f972c3df8ca19682e46b0ff2d24750dbb))
* **i18n:** word license, load and system causes in the page's language ([#2842](https://github.com/MustardSeedNetworks/stem/issues/2842)) ([440d08a](https://github.com/MustardSeedNetworks/stem/commit/440d08a3d770e00b4e23632ff9a8f3e66dd2716c))
* **i18n:** word refusals about runs, reports, settings, VLAN and storage ([#2840](https://github.com/MustardSeedNetworks/stem/issues/2840)) ([091dcdb](https://github.com/MustardSeedNetworks/stem/commit/091dcdb937b4374a45af4500f79211c55b81f239))
* **i18n:** word the refusals about devices and campaigns in Spanish too ([#2839](https://github.com/MustardSeedNetworks/stem/issues/2839)) ([260184c](https://github.com/MustardSeedNetworks/stem/commit/260184c63ed130dd67ae207d36521d6b2b4e8e8e))
* **i18n:** word the refusals of sign-in and updates in Spanish too ([#2836](https://github.com/MustardSeedNetworks/stem/issues/2836)) ([3795087](https://github.com/MustardSeedNetworks/stem/commit/3795087ce01f00e470a75778c1928d94123f5e84))
* keep the XDP program on the port for a whole run ([#2759](https://github.com/MustardSeedNetworks/stem/issues/2759)) ([1e9746e](https://github.com/MustardSeedNetworks/stem/commit/1e9746e7378fa38b70e9568d1c020e0672b9252d))
* **license:** say on every page why a license or a trial does not work ([#2829](https://github.com/MustardSeedNetworks/stem/issues/2829)) ([9c1d3b3](https://github.com/MustardSeedNetworks/stem/commit/9c1d3b3f31ad7fbeb93e70b0b6fb2c92f72fc9fd))
* **license:** say why a license or a trial is refused ([#2816](https://github.com/MustardSeedNetworks/stem/issues/2816)) ([c9d163a](https://github.com/MustardSeedNetworks/stem/commit/c9d163a4f7c0e209e6c93358ebb873e9ce27fa77))
* **refsession:** agree on two-way trials in a paired session ([#2784](https://github.com/MustardSeedNetworks/stem/issues/2784)) ([0a3371a](https://github.com/MustardSeedNetworks/stem/commit/0a3371a7765b018edd41ae1e87d5544c4269c3fa))
* say which packet path each test took ([#2751](https://github.com/MustardSeedNetworks/stem/issues/2751)) ([9eeeb6c](https://github.com/MustardSeedNetworks/stem/commit/9eeeb6c965c5ba21c672bfe0c1dea4c9f9760fe8))
* **twoway:** find the rates that both directions carry together ([#2803](https://github.com/MustardSeedNetworks/stem/issues/2803)) ([f6986bb](https://github.com/MustardSeedNetworks/stem/commit/f6986bb1fe8927e19523c3385023fe4f0ef86495))
* **twoway:** judge a two-way test and give its reasons ([#2807](https://github.com/MustardSeedNetworks/stem/issues/2807)) ([cbf4e1b](https://github.com/MustardSeedNetworks/stem/commit/cbf4e1b6be62eeb8512aff7bff345f30f87f62f7))
* **ui:** use the shared rail and phone menu ([#2757](https://github.com/MustardSeedNetworks/stem/issues/2757)) ([abf06d7](https://github.com/MustardSeedNetworks/stem/commit/abf06d7a1c3eddf1cad119321329c2025ef1d538))
* **update:** keep the service on its own data directory and take roots 0.79.0 ([#2748](https://github.com/MustardSeedNetworks/stem/issues/2748)) ([92f9942](https://github.com/MustardSeedNetworks/stem/commit/92f994295d050dee7755e9919e796ec42e7a4e52))
* **update:** say why the updater does not start, and finish a cut-off update within minutes ([#2821](https://github.com/MustardSeedNetworks/stem/issues/2821)) ([ecac7d9](https://github.com/MustardSeedNetworks/stem/commit/ecac7d97a24f137f40506f8bea2ecaf9b792c87e))
* **update:** show which update was undone, why, and what comes next ([#2761](https://github.com/MustardSeedNetworks/stem/issues/2761)) ([3e4a5d6](https://github.com/MustardSeedNetworks/stem/commit/3e4a5d6c51d2c6963d5b50b907f97370b11e0432))
* **update:** start an update only if it can be undone, and take roots 0.80.0 ([#2790](https://github.com/MustardSeedNetworks/stem/issues/2790)) ([5933330](https://github.com/MustardSeedNetworks/stem/commit/5933330b88723ccc2a869084d54686f4d1e92b23))


### Bug Fixes

* **api:** count the bytes of every paired session ([#2780](https://github.com/MustardSeedNetworks/stem/issues/2780)) ([8fc7e01](https://github.com/MustardSeedNetworks/stem/commit/8fc7e014af46241bdf405ccfd05be6ae9d2599bd))
* **api:** run a test setting that is left out with its default ([#2789](https://github.com/MustardSeedNetworks/stem/issues/2789)) ([c3de3de](https://github.com/MustardSeedNetworks/stem/commit/c3de3de91c684515a58d8f4ed0485f521654b681))
* **backup:** leave out old license files, and say so ([#2838](https://github.com/MustardSeedNetworks/stem/issues/2838)) ([ea4994f](https://github.com/MustardSeedNetworks/stem/commit/ea4994f7281dfa4efe97e8ef61e749a302d5df25))
* **backup:** say when a restored license is of another computer ([#2851](https://github.com/MustardSeedNetworks/stem/issues/2851)) ([564afd3](https://github.com/MustardSeedNetworks/stem/commit/564afd30cc057f723737a856e7b97b38f620d61f))
* **certify:** fail a two-way rate that a queue on the path hides ([#2850](https://github.com/MustardSeedNetworks/stem/issues/2850)) ([602412a](https://github.com/MustardSeedNetworks/stem/commit/602412a8f14c1d32606997e86bfab49bd5ca49b4))
* **certify:** send the two-way test to the reflector's port for it ([#2822](https://github.com/MustardSeedNetworks/stem/issues/2822)) ([c606a87](https://github.com/MustardSeedNetworks/stem/commit/c606a87e6c5eb88b3ff0b47aeae5061078059697))
* **cli:** give Windows its own advice when a command needs an administrator ([#2765](https://github.com/MustardSeedNetworks/stem/issues/2765)) ([c9dda08](https://github.com/MustardSeedNetworks/stem/commit/c9dda085c9220ae3236a9dd29e94c4bb0699373a))
* **cli:** keep stem logs -f going, and complete, when the log rotates ([#2773](https://github.com/MustardSeedNetworks/stem/issues/2773)) ([c75b4d1](https://github.com/MustardSeedNetworks/stem/commit/c75b4d18a2cc9d2716e6d3cb49074a763f8158ca))
* **cli:** suggest a test command that works ([#2776](https://github.com/MustardSeedNetworks/stem/issues/2776)) ([9e2dd5e](https://github.com/MustardSeedNetworks/stem/commit/9e2dd5e6dad142e4e5d45fddc4825cb98a716885))
* **dataplane:** count no answers to another test on this computer ([#2794](https://github.com/MustardSeedNetworks/stem/issues/2794)) ([988fad0](https://github.com/MustardSeedNetworks/stem/commit/988fad0f3697e9ba3833e522084d18babaa22aa2))
* **dataplane:** do not blame the device for a removed XDP program ([#2782](https://github.com/MustardSeedNetworks/stem/issues/2782)) ([8e24aac](https://github.com/MustardSeedNetworks/stem/commit/8e24aac1ebe0468ab10a88e1d325f71973bdf4a3))
* **dataplane:** judge no device by a test that lost its link ([#2787](https://github.com/MustardSeedNetworks/stem/issues/2787)) ([b66a5f7](https://github.com/MustardSeedNetworks/stem/commit/b66a5f7a0b6c842958b372c51be075ba5f1fac63))
* **help:** show commands on Windows as they are typed there ([#2771](https://github.com/MustardSeedNetworks/stem/issues/2771)) ([7a535cd](https://github.com/MustardSeedNetworks/stem/commit/7a535cdec1c6e1758913deae1416fdaf59d4389c))
* **i18n:** word the finding under a refused report field on the page ([#2844](https://github.com/MustardSeedNetworks/stem/issues/2844)) ([7e91dc0](https://github.com/MustardSeedNetworks/stem/commit/7e91dc034c2687e40371f33918f127b0d6f10d27))
* **license:** say what became of a trial that an earlier version saved ([#2853](https://github.com/MustardSeedNetworks/stem/issues/2853)) ([10ad2d4](https://github.com/MustardSeedNetworks/stem/commit/10ad2d474430bc908c27d1454c1540fca9c2ff35))
* **license:** show the whole License page in the chosen language ([#2841](https://github.com/MustardSeedNetworks/stem/issues/2841)) ([644640d](https://github.com/MustardSeedNetworks/stem/commit/644640d0b01cf55626cd91729ce36b2e8614ef68))
* **macos:** install the app at the package's version ([#2828](https://github.com/MustardSeedNetworks/stem/issues/2828)) ([6e3493c](https://github.com/MustardSeedNetworks/stem/commit/6e3493c6df1a5f7ccc7cfff4f7bda6894f874e5d))
* make the commands follow the Windows service's settings ([#2802](https://github.com/MustardSeedNetworks/stem/issues/2802)) ([6738292](https://github.com/MustardSeedNetworks/stem/commit/6738292ebe437bd8b2c9893a612666da4df1912c))
* **packaging:** ship the license with every Linux and macOS package ([#2805](https://github.com/MustardSeedNetworks/stem/issues/2805)) ([eeac0aa](https://github.com/MustardSeedNetworks/stem/commit/eeac0aaebe3ea97a2340f82eb389cd82eb038bc2))
* **refsession:** keep a two-way test's session on a path slower than its ports ([#2834](https://github.com/MustardSeedNetworks/stem/issues/2834)) ([8f1bedd](https://github.com/MustardSeedNetworks/stem/commit/8f1beddfebb2dcd473abbf24bcba9fa3ab353687))
* **refsession:** refuse a session rate too small to pace ([#2778](https://github.com/MustardSeedNetworks/stem/issues/2778)) ([c6002fa](https://github.com/MustardSeedNetworks/stem/commit/c6002fadc967b58c2ce62abdece3fd800a419470))
* **release:** leave the service as the operator had it after an upgrade ([#2753](https://github.com/MustardSeedNetworks/stem/issues/2753)) ([1e33a7b](https://github.com/MustardSeedNetworks/stem/commit/1e33a7b5d2a6aa00a1c95c1dcc14b5c9ae1b3ca7))
* **rfc2544:** count what a pause of this computer lets through ([#2796](https://github.com/MustardSeedNetworks/stem/issues/2796)) ([46efff4](https://github.com/MustardSeedNetworks/stem/commit/46efff4b3e1fbfd03e273c8ae22138d4ae45f310))
* say why a run has no verdict and count only sent probes ([#2762](https://github.com/MustardSeedNetworks/stem/issues/2762)) ([98b46ce](https://github.com/MustardSeedNetworks/stem/commit/98b46ce904536a0fe8698c8084fea20555ec6518))
* say why XDP is not used, and why a two-way test ended ([#2825](https://github.com/MustardSeedNetworks/stem/issues/2825)) ([9c9a18b](https://github.com/MustardSeedNetworks/stem/commit/9c9a18b477f645671793b58fd1c87c3f93c88b31))
* tell the service's data directory by what it is ([#2798](https://github.com/MustardSeedNetworks/stem/issues/2798)) ([8b93601](https://github.com/MustardSeedNetworks/stem/commit/8b93601ff88453ee5184c241ce4654e9f35855f1))
* **update:** show updates that wait or fail early, with roots 0.82.0 ([#2824](https://github.com/MustardSeedNetworks/stem/issues/2824)) ([f83a88e](https://github.com/MustardSeedNetworks/stem/commit/f83a88efa6f76d352afb0860d585b59a27bef013))


### Code Refactoring

* **api:** remove the unused event stream ([#2769](https://github.com/MustardSeedNetworks/stem/issues/2769)) ([31432c6](https://github.com/MustardSeedNetworks/stem/commit/31432c6e5e623ed1fff3ec30a8e687b14c649f52))
* drop code that only serves files and settings of earlier versions ([#2755](https://github.com/MustardSeedNetworks/stem/issues/2755)) ([99a94f3](https://github.com/MustardSeedNetworks/stem/commit/99a94f3d3cc3c6f2dc709676dd8cdcef4e3f370f))
* **logging:** keep the end of the log with roots ([#2846](https://github.com/MustardSeedNetworks/stem/issues/2846)) ([20848fa](https://github.com/MustardSeedNetworks/stem/commit/20848fa0c0f601b00af545aa8bc6224a79fe8f09))


### Tests

* notice a Go test that skips itself in every job ([#2848](https://github.com/MustardSeedNetworks/stem/issues/2848)) ([716a7d2](https://github.com/MustardSeedNetworks/stem/commit/716a7d2490d0b44fe5763d3066f73f388e45886a))
* run the tests that nothing ran ([#2812](https://github.com/MustardSeedNetworks/stem/issues/2812)) ([cf86926](https://github.com/MustardSeedNetworks/stem/commit/cf869260eeb0774b11daf7d796928a3a48f1f67d))
* wait on for a frame after a signal ([#2854](https://github.com/MustardSeedNetworks/stem/issues/2854)) ([d538610](https://github.com/MustardSeedNetworks/stem/commit/d53861014305a9b27e51d2f8629e634ac9d8bc3b))


### Continuous Integration

* run the full suite every night and hold releases on a red one ([#2767](https://github.com/MustardSeedNetworks/stem/issues/2767)) ([c3add51](https://github.com/MustardSeedNetworks/stem/commit/c3add5157274ea198265d2eb8f16509f89853b77))

## [0.57.0](https://github.com/MustardSeedNetworks/stem/compare/v0.56.0...v0.57.0) (2026-12-26)


### Features

* **api:** give every failed test a code and its values ([#2734](https://github.com/MustardSeedNetworks/stem/issues/2734)) ([18ef2a8](https://github.com/MustardSeedNetworks/stem/commit/18ef2a8ff5010abb3fa11fd977bc8a9faf56a7ce))
* **auth:** check the session next to each change ([#2693](https://github.com/MustardSeedNetworks/stem/issues/2693)) ([849e739](https://github.com/MustardSeedNetworks/stem/commit/849e7391c16bddacdaf3c3331a87a9d19003f8fa))
* **campaigns:** make one signed report of a campaign ([#2698](https://github.com/MustardSeedNetworks/stem/issues/2698)) ([742b4a0](https://github.com/MustardSeedNetworks/stem/commit/742b4a0bd7fd2b068da3b46217c6e9de173c1d10))
* **campaigns:** run every test on paired devices ([#2710](https://github.com/MustardSeedNetworks/stem/issues/2710)) ([1418607](https://github.com/MustardSeedNetworks/stem/commit/141860775ff55a7149a230e7a68428235b081ec6))
* **dataplane:** send test frames on a VLAN and compare their tags ([#2719](https://github.com/MustardSeedNetworks/stem/issues/2719)) ([5cf65bb](https://github.com/MustardSeedNetworks/stem/commit/5cf65bb4e91a18a8c067c505fcf82bc038580db3))
* **dataplane:** send test frames with a DSCP value and compare it ([#2729](https://github.com/MustardSeedNetworks/stem/issues/2729)) ([0f21f71](https://github.com/MustardSeedNetworks/stem/commit/0f21f71276ecff4df08b2c268fa26771965f1d98))
* fail a test whose VLAN tag or DSCP value changed on the way ([#2740](https://github.com/MustardSeedNetworks/stem/issues/2740)) ([b08008c](https://github.com/MustardSeedNetworks/stem/commit/b08008cee5a0921a460890063ee89e0ce98604b6))
* **license:** warn before a license ends and explain an ended one ([#2705](https://github.com/MustardSeedNetworks/stem/issues/2705)) ([a5d9006](https://github.com/MustardSeedNetworks/stem/commit/a5d90061b159dcc52e8ea0149302c88860f48d66))
* **pairing:** have a paired device prove itself before every test ([#2703](https://github.com/MustardSeedNetworks/stem/issues/2703)) ([a55db35](https://github.com/MustardSeedNetworks/stem/commit/a55db350b22e6294ac5af199ac4ab5d812f68796))
* **pairing:** refuse a test its reflector would not answer ([#2716](https://github.com/MustardSeedNetworks/stem/issues/2716)) ([4b16cc7](https://github.com/MustardSeedNetworks/stem/commit/4b16cc714c170fa2cd5c9a036e67e482ac462097))
* probe a saved device on the VLAN that the tests use ([#2738](https://github.com/MustardSeedNetworks/stem/issues/2738)) ([6b6b7fd](https://github.com/MustardSeedNetworks/stem/commit/6b6b7fdafb8b346e6e3c40b1e35f8906c486e283))
* say why a campaign ended in the reader's language ([#2737](https://github.com/MustardSeedNetworks/stem/issues/2737)) ([20b0abd](https://github.com/MustardSeedNetworks/stem/commit/20b0abdb69b6b0c2addfc9c703674512996dc02c))
* say why a test gave no pass in the reader's language ([#2736](https://github.com/MustardSeedNetworks/stem/issues/2736)) ([3658207](https://github.com/MustardSeedNetworks/stem/commit/3658207e8fe5d3918ac92b6c11bb2f73b6e3ebb5))
* send every test on a VLAN ([#2721](https://github.com/MustardSeedNetworks/stem/issues/2721)) ([921ce84](https://github.com/MustardSeedNetworks/stem/commit/921ce845cb212f649e3f32e5ed29267dd4c6d51b))
* test with a DSCP value from the page, the API and the terminal ([#2731](https://github.com/MustardSeedNetworks/stem/issues/2731)) ([d74d0e8](https://github.com/MustardSeedNetworks/stem/commit/d74d0e8a77d25338dbba01fd51c03ea60b456d5e))
* **ui:** add the campaigns page ([#2715](https://github.com/MustardSeedNetworks/stem/issues/2715)) ([cbfcc54](https://github.com/MustardSeedNetworks/stem/commit/cbfcc544909a1bcfc751da5a4272f8306b93b0df))
* **ui:** say why a test failed in the reader's language ([#2735](https://github.com/MustardSeedNetworks/stem/issues/2735)) ([a85afee](https://github.com/MustardSeedNetworks/stem/commit/a85afeef94cbd9f029ce06053aaa79d5faea89dd)), closes [#2713](https://github.com/MustardSeedNetworks/stem/issues/2713)


### Bug Fixes

* **api:** stop a run at every moment, also while its test opens ([#2722](https://github.com/MustardSeedNetworks/stem/issues/2722)) ([060c02e](https://github.com/MustardSeedNetworks/stem/commit/060c02ebbd6f8240345b118fe12f4a32e3863168))
* call the product Stem everywhere a user sees it ([#2714](https://github.com/MustardSeedNetworks/stem/issues/2714)) ([50b7887](https://github.com/MustardSeedNetworks/stem/commit/50b7887b2348c7830872545005b4e8c643bc8171))
* **campaigns:** free the runs before a campaign reads as over ([#2695](https://github.com/MustardSeedNetworks/stem/issues/2695)) ([7400264](https://github.com/MustardSeedNetworks/stem/commit/74002642aa36e05e74c31d8c3c2466ffa9cbd829))
* **certify:** call a service nobody answered not measured ([#2707](https://github.com/MustardSeedNetworks/stem/issues/2707)) ([bb19429](https://github.com/MustardSeedNetworks/stem/commit/bb19429c00953aae9d6fb802f2627e6f3fc07f52)), closes [#2635](https://github.com/MustardSeedNetworks/stem/issues/2635)
* **dataplane:** count only answers from the reflector under test ([#2694](https://github.com/MustardSeedNetworks/stem/issues/2694)) ([a2f45fd](https://github.com/MustardSeedNetworks/stem/commit/a2f45fd9692582bd8c720ad762abc0a531822a3b)), closes [#2684](https://github.com/MustardSeedNetworks/stem/issues/2684)
* **dataplane:** don't blame the path for this computer's own waits ([#2697](https://github.com/MustardSeedNetworks/stem/issues/2697)) ([2a51934](https://github.com/MustardSeedNetworks/stem/commit/2a51934f7d765c15981da31a537e4ee9f933158a)), closes [#2685](https://github.com/MustardSeedNetworks/stem/issues/2685)
* **dataplane:** keep every test of a run on the same packet path ([#2743](https://github.com/MustardSeedNetworks/stem/issues/2743)) ([bb3c10d](https://github.com/MustardSeedNetworks/stem/commit/bb3c10d12f33ab8ce85afec92af8edc7f74c83b7))
* **dataplane:** leave no queue standing at the card on a full line ([#2733](https://github.com/MustardSeedNetworks/stem/issues/2733)) ([9d6c473](https://github.com/MustardSeedNetworks/stem/commit/9d6c47349315a3b84836075f1af9774dfeac3bde))
* **dataplane:** repeat a step this computer sent too slowly ([#2718](https://github.com/MustardSeedNetworks/stem/issues/2718)) ([123355b](https://github.com/MustardSeedNetworks/stem/commit/123355bbcdfc65bff2b033e1c3cb3e63ba720707))
* **dataplane:** say in the result what a pause of this computer did ([#2739](https://github.com/MustardSeedNetworks/stem/issues/2739)) ([8179457](https://github.com/MustardSeedNetworks/stem/commit/81794572a7f4902366a1ce5368ffec050a16dc73))
* **reflector:** answer every Stem test on the MSN profile ([#2711](https://github.com/MustardSeedNetworks/stem/issues/2711)) ([9c495e6](https://github.com/MustardSeedNetworks/stem/commit/9c495e68f70ccf5318641e5198b16a8cdbe4beec))
* **reflector:** keep the VLAN tag whatever the network card does ([#2706](https://github.com/MustardSeedNetworks/stem/issues/2706)) ([bf52405](https://github.com/MustardSeedNetworks/stem/commit/bf52405eda80a9f090c559df5cbd5d69fb10355a)), closes [#2680](https://github.com/MustardSeedNetworks/stem/issues/2680)
* **reflector:** send the VLAN tag back with the answer ([#2702](https://github.com/MustardSeedNetworks/stem/issues/2702)) ([0b64755](https://github.com/MustardSeedNetworks/stem/commit/0b64755b1d64d1145d39981f21ad50c662b57275)), closes [#2680](https://github.com/MustardSeedNetworks/stem/issues/2680)
* **rfc2544:** give back-to-back a result when this computer pauses ([#2744](https://github.com/MustardSeedNetworks/stem/issues/2744)) ([cbc1e6d](https://github.com/MustardSeedNetworks/stem/commit/cbc1e6d8d07fdfe1940edf237ce0f3264cd06605))
* **setup:** clear the setup code when the account is made by command ([#2712](https://github.com/MustardSeedNetworks/stem/issues/2712)) ([8b41169](https://github.com/MustardSeedNetworks/stem/commit/8b411699fa57ca362a1acfffccbe6634966a9557))
* **support:** list what a support bundle could not read ([#2701](https://github.com/MustardSeedNetworks/stem/issues/2701)) ([aabecc9](https://github.com/MustardSeedNetworks/stem/commit/aabecc9e3c33762500b94f23887b58fb2328d72f))
* **ui:** show exactly the settings each test uses ([#2708](https://github.com/MustardSeedNetworks/stem/issues/2708)) ([752a9c9](https://github.com/MustardSeedNetworks/stem/commit/752a9c912bbb22061f8b4eef30b031b6d645061a)), closes [#2687](https://github.com/MustardSeedNetworks/stem/issues/2687)
* **update:** update a Windows MSI install with the MSI ([#2709](https://github.com/MustardSeedNetworks/stem/issues/2709)) ([77bbd7e](https://github.com/MustardSeedNetworks/stem/commit/77bbd7e5e91f9a10bd79ec00163ca7c411a258b4))
* wait for a link that Stem restarted itself ([#2728](https://github.com/MustardSeedNetworks/stem/issues/2728)) ([5fbc441](https://github.com/MustardSeedNetworks/stem/commit/5fbc44150e0ca1df1644f665935abecd523fa6c5)), closes [#2723](https://github.com/MustardSeedNetworks/stem/issues/2723)


### Code Refactoring

* **dataplane:** remove the unused Y.1564 test of several services ([#2724](https://github.com/MustardSeedNetworks/stem/issues/2724)) ([ed13491](https://github.com/MustardSeedNetworks/stem/commit/ed134918678efc775d90701913ab5df7979046b8))
* **dataplane:** remove unused IPv6 code ([#2717](https://github.com/MustardSeedNetworks/stem/issues/2717)) ([eb32c0b](https://github.com/MustardSeedNetworks/stem/commit/eb32c0b570cddc47c28ec8c7c917e2c564b4b200))


### Tests

* **ui:** load one jsdom per worker ([#2699](https://github.com/MustardSeedNetworks/stem/issues/2699)) ([5310e2d](https://github.com/MustardSeedNetworks/stem/commit/5310e2d2e38349303917a3f5088f6678628d9e91))


### Continuous Integration

* move to .github 1.41.0 and split the Windows installer check ([#2746](https://github.com/MustardSeedNetworks/stem/issues/2746)) ([af35dae](https://github.com/MustardSeedNetworks/stem/commit/af35daea907122c0fda5badc11f93704bcd9e0f2))
* run every C test ([#2730](https://github.com/MustardSeedNetworks/stem/issues/2730)) ([d36eaad](https://github.com/MustardSeedNetworks/stem/commit/d36eaad5824eaca76f286691b5864c867ab5a70b))

## [0.56.0](https://github.com/MustardSeedNetworks/stem/compare/v0.55.0...v0.56.0) (2026-12-25)


### ⚠ BREAKING CHANGES

* **update:** require the version in a rollback request, and never let one wait for a run ([#2671](https://github.com/MustardSeedNetworks/stem/issues/2671))
* **devices:** in the output of stem status --json, failing is a list of check and error pairs, and uiBuildHash is now uiBuild.
* **api:** the measurements in results, live runs and exports have new names, for example maxRateMbps instead of MaxRateMbps. Saved runs keep the old ones.

### Features

* **api:** describe what each operation takes, answers and needs ([#2647](https://github.com/MustardSeedNetworks/stem/issues/2647)) ([65300af](https://github.com/MustardSeedNetworks/stem/commit/65300af9d112d2b45f0f56f9d97ba1cba2e424c1))
* **api:** give every measurement field a camelCase name ([#2634](https://github.com/MustardSeedNetworks/stem/issues/2634)) ([50ea96e](https://github.com/MustardSeedNetworks/stem/commit/50ea96e8948929b825ac246713061d26862d7f5c))
* **campaigns:** start a campaign at a set time ([#2665](https://github.com/MustardSeedNetworks/stem/issues/2665)) ([2ec0b44](https://github.com/MustardSeedNetworks/stem/commit/2ec0b44d388f3a0f52ed686fa27d17d074a2c81b))
* **campaigns:** test several devices one after the other ([#2622](https://github.com/MustardSeedNetworks/stem/issues/2622)) ([4358281](https://github.com/MustardSeedNetworks/stem/commit/4358281095363861b06e9307c7321ebf8bc1b6ff))
* **certify:** measure TCP throughput the way RFC 6349 describes ([#2643](https://github.com/MustardSeedNetworks/stem/issues/2643)) ([336c71e](https://github.com/MustardSeedNetworks/stem/commit/336c71efc8f798e7b8db45e17d0bc8d08f6d65b6))
* **devices:** pair each saved device with its own reflector ([#2660](https://github.com/MustardSeedNetworks/stem/issues/2660)) ([dd320eb](https://github.com/MustardSeedNetworks/stem/commit/dd320eb9644cb8e5225c20a8e9669a8ae87d7ec1))
* **pairing:** keep one pairing for each device ([#2655](https://github.com/MustardSeedNetworks/stem/issues/2655)) ([ce94c46](https://github.com/MustardSeedNetworks/stem/commit/ce94c46ab5f46d748d13a090266edd10f77f6646))
* **reflector:** pair a test master with a reflector, and test broadcast forwarding ([#2626](https://github.com/MustardSeedNetworks/stem/issues/2626)) ([bdfa6a9](https://github.com/MustardSeedNetworks/stem/commit/bdfa6a946048c2b9fe0fe088e6b9733d4d21870c))
* **report:** make a signed PDF report of any stored run ([#2650](https://github.com/MustardSeedNetworks/stem/issues/2650)) ([5bf8e26](https://github.com/MustardSeedNetworks/stem/commit/5bf8e266b93aab07fffdeb9bb53cc48a85b1dca8))
* **ui:** create a run's PDF report from the Results page ([#2653](https://github.com/MustardSeedNetworks/stem/issues/2653)) ([9004414](https://github.com/MustardSeedNetworks/stem/commit/900441411acf51efee514efb10dc7320801355ac))


### Bug Fixes

* **auth:** give session renewal its own rate limit ([#2652](https://github.com/MustardSeedNetworks/stem/issues/2652)) ([9c1b8a4](https://github.com/MustardSeedNetworks/stem/commit/9c1b8a4387741734e28c816a43dd1f0a9050beda))
* **certify:** judge the receive window by when it held TCP back ([#2658](https://github.com/MustardSeedNetworks/stem/issues/2658)) ([329d4f2](https://github.com/MustardSeedNetworks/stem/commit/329d4f21b377aecd16ead0ac00d8c87786518c3d))
* **certify:** open the broadcast session at the run's peer ([#2646](https://github.com/MustardSeedNetworks/stem/issues/2646)) ([56430bc](https://github.com/MustardSeedNetworks/stem/commit/56430bca2869660aa3af4a5a2322a3fc8e0048ed))
* **dataplane:** look libxdp up when an AF_XDP socket is opened ([#2639](https://github.com/MustardSeedNetworks/stem/issues/2639)) ([7525df6](https://github.com/MustardSeedNetworks/stem/commit/7525df6e42130f3972b2ed1015b7ed7366a761e0))
* decide each limit once, and never show a pass beside no verdict ([#2668](https://github.com/MustardSeedNetworks/stem/issues/2668)) ([46198ea](https://github.com/MustardSeedNetworks/stem/commit/46198ea591c731235957fbf9f2402c05c7e7eea9))
* **help:** describe what Stem really does ([#2649](https://github.com/MustardSeedNetworks/stem/issues/2649)) ([1e1fbda](https://github.com/MustardSeedNetworks/stem/commit/1e1fbdab983af48b20b6aaf80c6968bff8f89dfb))
* **macos:** flush the launchd files the package installs ([#2644](https://github.com/MustardSeedNetworks/stem/issues/2644)) ([59fbe64](https://github.com/MustardSeedNetworks/stem/commit/59fbe64707786d80708bdc1e177e7cd1b2177145))
* **macos:** start stem again after a kill or a failed exit ([#2672](https://github.com/MustardSeedNetworks/stem/issues/2672)) ([a87fdaa](https://github.com/MustardSeedNetworks/stem/commit/a87fdaa6dfeaffe73f2fbc243253fc3c71e650a8))
* **packaging:** refuse removal while an update is unfinished ([#2691](https://github.com/MustardSeedNetworks/stem/issues/2691)) ([fc7d24e](https://github.com/MustardSeedNetworks/stem/commit/fc7d24e40a7f20a131353a7f019203c2fef03fea))
* refuse a test above its link's speed ([#2663](https://github.com/MustardSeedNetworks/stem/issues/2663)) ([ce47a35](https://github.com/MustardSeedNetworks/stem/commit/ce47a355f3a51e74cbe190998d24ab8da511522f))
* **ui:** keep design exceptions next to the code and drop the accepted lists ([#2679](https://github.com/MustardSeedNetworks/stem/issues/2679)) ([dd44865](https://github.com/MustardSeedNetworks/stem/commit/dd44865c4f3379212ec23236c42d010fe8e9c478))
* **update:** require the version in a rollback request, and never let one wait for a run ([#2671](https://github.com/MustardSeedNetworks/stem/issues/2671)) ([15a3924](https://github.com/MustardSeedNetworks/stem/commit/15a39241ae5aff3fae8c327238ed522821cb1593))


### Documentation

* say what 0.55.0 tests, and where tests run ([#2641](https://github.com/MustardSeedNetworks/stem/issues/2641)) ([ccc32bd](https://github.com/MustardSeedNetworks/stem/commit/ccc32bdaccf0284c10f5e73a2b4f663df7390e6c))


### Tests

* **campaigns:** let a revoked token stop the first test or not ([#2670](https://github.com/MustardSeedNetworks/stem/issues/2670)) ([8843555](https://github.com/MustardSeedNetworks/stem/commit/884355546f81134a6c3e948d76e881e36ceb69da))
* **ci:** give the release age test a fixed clock ([#2674](https://github.com/MustardSeedNetworks/stem/issues/2674)) ([f621a3e](https://github.com/MustardSeedNetworks/stem/commit/f621a3ea5665a0ea78beaf4877704ad946c51be1))


### Continuous Integration

* keep full pull request runs for changes to CI and the test setup ([#2662](https://github.com/MustardSeedNetworks/stem/issues/2662)) ([463da5f](https://github.com/MustardSeedNetworks/stem/commit/463da5fb3b94ff62ec28ad57af607f0b4614733a)), closes [#2661](https://github.com/MustardSeedNetworks/stem/issues/2661)
* **release:** publish only the files that were tested ([#2667](https://github.com/MustardSeedNetworks/stem/issues/2667)) ([8104cf9](https://github.com/MustardSeedNetworks/stem/commit/8104cf98792f4602a9efdbce00d9b74a1973a5ab))
* run the picture test on a pull request that changes the ui ([#2683](https://github.com/MustardSeedNetworks/stem/issues/2683)) ([0b36657](https://github.com/MustardSeedNetworks/stem/commit/0b3665771fb08a02f2e4ec6b8916b02387b14648))

## [0.55.0](https://github.com/MustardSeedNetworks/stem/compare/v0.54.0...v0.55.0) (2026-12-23)


### ⚠ BREAKING CHANGES

* **testmaster:** make each test's name, result and settings say what it does ([#2604](https://github.com/MustardSeedNetworks/stem/issues/2604))
* **dataplane:** count each frame once, and judge TSN on what it measured ([#2593](https://github.com/MustardSeedNetworks/stem/issues/2593))

### Features

* **api:** let scripts sign in with API tokens ([#2600](https://github.com/MustardSeedNetworks/stem/issues/2600)) ([dee4bf7](https://github.com/MustardSeedNetworks/stem/commit/dee4bf7f7727411d060775341da8e925a6277aa5))
* **report:** sign PDF reports and verify them offline ([#2588](https://github.com/MustardSeedNetworks/stem/issues/2588)) ([48d2b3c](https://github.com/MustardSeedNetworks/stem/commit/48d2b3c09171d886fc34b9a9f317a0415ba61cb9))
* **runs:** keep the run history on the daemon ([#2596](https://github.com/MustardSeedNetworks/stem/issues/2596)) ([9e952f3](https://github.com/MustardSeedNetworks/stem/commit/9e952f33b3c5c721e2a954d3c489413da452a130))
* **support:** back up the run history ([#2606](https://github.com/MustardSeedNetworks/stem/issues/2606)) ([7b91af2](https://github.com/MustardSeedNetworks/stem/commit/7b91af25aebc9fb70a01fc4542daef6a5172052e))
* **ui:** move to ui-shared 0.11.0 and keep a missing page file to its page ([#2597](https://github.com/MustardSeedNetworks/stem/issues/2597)) ([2b8349c](https://github.com/MustardSeedNetworks/stem/commit/2b8349c4fcc7f113ea8aefdb45cdedc5b1e31759))
* **ui:** say when a copy fails, and catch small screenshot changes ([#2619](https://github.com/MustardSeedNetworks/stem/issues/2619)) ([ce23027](https://github.com/MustardSeedNetworks/stem/commit/ce23027fc4aadb50d3be4c301d1c40d3e0212e5e))


### Bug Fixes

* **auth:** keep the session when a refresh is not answered ([#2607](https://github.com/MustardSeedNetworks/stem/issues/2607)) ([61cb932](https://github.com/MustardSeedNetworks/stem/commit/61cb932174b2757b1b4b77098bbd0fde62eef824))
* **cli:** refuse reflect flags and profiles the daemon ignores or rejects ([#2580](https://github.com/MustardSeedNetworks/stem/issues/2580)) ([b40c8ba](https://github.com/MustardSeedNetworks/stem/commit/b40c8ba41a750af7220f0e7ee841f6ee6c2318a4))
* **dataplane:** count each frame once, and judge TSN on what it measured ([#2593](https://github.com/MustardSeedNetworks/stem/issues/2593)) ([a385e24](https://github.com/MustardSeedNetworks/stem/commit/a385e24c9be1b9159bd255373a1b880f128ee2be)), closes [#2519](https://github.com/MustardSeedNetworks/stem/issues/2519)
* **dataplane:** make up lost time evenly, not in a burst ([#2573](https://github.com/MustardSeedNetworks/stem/issues/2573)) ([657003b](https://github.com/MustardSeedNetworks/stem/commit/657003b8667bf29470ff19b3cf104e89af81e5c4))
* **install:** keep data on removal, uninstall on macOS, trust the service's own certificate ([#2603](https://github.com/MustardSeedNetworks/stem/issues/2603)) ([4830755](https://github.com/MustardSeedNetworks/stem/commit/48307550aaef1d2f15a14b6cf6b41f7d2bdd306e))
* **macos:** put the stem command on the PATH ([#2584](https://github.com/MustardSeedNetworks/stem/issues/2584)) ([a6d8699](https://github.com/MustardSeedNetworks/stem/commit/a6d86996e27de303895640ac05cba87c389a2afb))
* **support:** back up and restore the TLS key from a Windows console ([#2575](https://github.com/MustardSeedNetworks/stem/issues/2575)) ([da7c75d](https://github.com/MustardSeedNetworks/stem/commit/da7c75ddbcc5283744573a286b5e75bb6d872adc))
* **testmaster:** make each test's name, result and settings say what it does ([#2604](https://github.com/MustardSeedNetworks/stem/issues/2604)) ([a02e488](https://github.com/MustardSeedNetworks/stem/commit/a02e4880a002d1c30031ed846ac06077cfdad5ad))
* **testmaster:** test the EIR, and stop blaming the device for a busy computer ([#2616](https://github.com/MustardSeedNetworks/stem/issues/2616)) ([f9cc188](https://github.com/MustardSeedNetworks/stem/commit/f9cc188ca9ddca3d78901060a2712bff499f2956))
* **tls:** make the certificate firefox accepts, and finish cut-off updates ([#2615](https://github.com/MustardSeedNetworks/stem/issues/2615)) ([30c323a](https://github.com/MustardSeedNetworks/stem/commit/30c323a70e02f6769234733420e6c5a973dfe0a2))
* **ui:** stay signed in across a reload, and reconnect after a restart ([#2574](https://github.com/MustardSeedNetworks/stem/issues/2574)) ([51970ce](https://github.com/MustardSeedNetworks/stem/commit/51970ce09f7305d26a409fed8a85eaa9e1c54946))
* **update:** keep a manual update from starting a second updater ([#2594](https://github.com/MustardSeedNetworks/stem/issues/2594)) ([8fb4dc5](https://github.com/MustardSeedNetworks/stem/commit/8fb4dc56152e757300c263a4f4d98efd04a0c031)), closes [#2581](https://github.com/MustardSeedNetworks/stem/issues/2581)
* **update:** keep the updater alive during an update on macOS ([#2610](https://github.com/MustardSeedNetworks/stem/issues/2610)) ([c8d065b](https://github.com/MustardSeedNetworks/stem/commit/c8d065b8594186eb5649c0bed0555bd2714a799e))


### Code Refactoring

* **api:** start a run without an HTTP request ([#2617](https://github.com/MustardSeedNetworks/stem/issues/2617)) ([fb5af7a](https://github.com/MustardSeedNetworks/stem/commit/fb5af7a3f0ac545fedfbcf8ccd9e761381df7ba5))


### Documentation

* say where Stem's tests run and that Free needs no key ([#2591](https://github.com/MustardSeedNetworks/stem/issues/2591)) ([b5233f7](https://github.com/MustardSeedNetworks/stem/commit/b5233f7a779802bb878729d47e2ad7504fe17bae))


### Tests

* **ui:** check contrast, 200% zoom and keyboard use on every page ([#2577](https://github.com/MustardSeedNetworks/stem/issues/2577)) ([236b639](https://github.com/MustardSeedNetworks/stem/commit/236b63942f530088f5fad87e271c24e58387687f))


### Continuous Integration

* **release:** publish a release only after its draft passed the acceptance run ([#2629](https://github.com/MustardSeedNetworks/stem/issues/2629)) ([9de704f](https://github.com/MustardSeedNetworks/stem/commit/9de704f2806825d50de88fe09f82acd4646bd2e2))
* require the Windows uninstall tests again and test an upgrade ([#2592](https://github.com/MustardSeedNetworks/stem/issues/2592)) ([0f7d79a](https://github.com/MustardSeedNetworks/stem/commit/0f7d79a21d299fb2a60dcabb4c01f784924ea18e))
* run the short Linux checks in one job ([#2602](https://github.com/MustardSeedNetworks/stem/issues/2602)) ([cd1bacc](https://github.com/MustardSeedNetworks/stem/commit/cd1bacc4b6b36441eb0657ea63281bd9100cef62))

## [0.54.0](https://github.com/MustardSeedNetworks/stem/compare/v0.53.1...v0.54.0) (2026-12-22)


### ⚠ BREAKING CHANGES

* **rfc2544:** rebuild back-to-back, recovery and reset on one stream ([#2568](https://github.com/MustardSeedNetworks/stem/issues/2568))
* **dataplane:** never pass a device the test master did not load ([#2554](https://github.com/MustardSeedNetworks/stem/issues/2554))

### Features

* **auth:** log factor and password changes under the fleet's audit events ([#2564](https://github.com/MustardSeedNetworks/stem/issues/2564)) ([85458e8](https://github.com/MustardSeedNetworks/stem/commit/85458e8bc0b57608eb7bf51a2997872498a6124c))
* **settings:** back up and restore settings, show health, download diagnostics ([#2508](https://github.com/MustardSeedNetworks/stem/issues/2508)) ([2e00c18](https://github.com/MustardSeedNetworks/stem/commit/2e00c187a69a6b38c8e2b80e6f39afba50ab7350))
* **ui:** sign-in, recovery and account on auth-ui 0.18.1 (UI-AUTH-STEM) ([#2478](https://github.com/MustardSeedNetworks/stem/issues/2478)) ([df80632](https://github.com/MustardSeedNetworks/stem/commit/df806328cc7a95db21f6e28d503f4f3657c71f42))


### Bug Fixes

* **build:** pin @babel/core to 7 so defaulted props are compiled ([#2551](https://github.com/MustardSeedNetworks/stem/issues/2551)) ([ef8f2e2](https://github.com/MustardSeedNetworks/stem/commit/ef8f2e21bb7bd29cff415cdf3c1d3b65cc706736))
* **cli:** keep the service account its files, report unreadable settings ([#2536](https://github.com/MustardSeedNetworks/stem/issues/2536)) ([7190ea5](https://github.com/MustardSeedNetworks/stem/commit/7190ea53d9b98fa68f9a292573c75669489cf7fd)), closes [#2535](https://github.com/MustardSeedNetworks/stem/issues/2535)
* **cli:** leave the start at boot alone unless --at-boot is given ([#2571](https://github.com/MustardSeedNetworks/stem/issues/2571)) ([8711c6a](https://github.com/MustardSeedNetworks/stem/commit/8711c6a8c6dbfb8675d90246565656d84f58ebf4))
* **dataplane:** never pass a device the test master did not load ([#2554](https://github.com/MustardSeedNetworks/stem/issues/2554)) ([fe188bd](https://github.com/MustardSeedNetworks/stem/commit/fe188bdd86747462f08d7ef83ad6d2f510b424f5))
* **reflector:** never answer a broadcast or multicast frame ([#2570](https://github.com/MustardSeedNetworks/stem/issues/2570)) ([fccc0cf](https://github.com/MustardSeedNetworks/stem/commit/fccc0cfd9b6ee77b9e4677822cf8eeb670e819bd)), closes [#2569](https://github.com/MustardSeedNetworks/stem/issues/2569)
* **rfc2544:** rebuild back-to-back, recovery and reset on one stream ([#2568](https://github.com/MustardSeedNetworks/stem/issues/2568)) ([5da48b5](https://github.com/MustardSeedNetworks/stem/commit/5da48b5b4dc6cb6909595edd0935fe3cd9f0e97d))
* **rfc2544:** run the frame loss step the operator set, refuse bidirectional ([#2511](https://github.com/MustardSeedNetworks/stem/issues/2511)) ([05bd020](https://github.com/MustardSeedNetworks/stem/commit/05bd020516c095bfaf5e085260a03ecbdf3d10d6))
* **support:** carry the license in a backup from where it lives now ([#2559](https://github.com/MustardSeedNetworks/stem/issues/2559)) ([4263bb0](https://github.com/MustardSeedNetworks/stem/commit/4263bb0f305fc4487467c76b8dafe20cfdfe9014))
* **ui:** show why a config form refuses a cross-field limit ([#2565](https://github.com/MustardSeedNetworks/stem/issues/2565)) ([4613bb3](https://github.com/MustardSeedNetworks/stem/commit/4613bb35c0a65d0e8be8e95c5422c5e4d517f188))


### Code Refactoring

* **ui:** drop legacy theme modules, use auth-ui RestartProgress ([#2561](https://github.com/MustardSeedNetworks/stem/issues/2561)) ([ff50606](https://github.com/MustardSeedNetworks/stem/commit/ff506066a02470c8f569253ac783a9ab32bbc190)), closes [#2475](https://github.com/MustardSeedNetworks/stem/issues/2475)


### Continuous Integration

* adopt the shared workflows, security gate and repo checks ([#2515](https://github.com/MustardSeedNetworks/stem/issues/2515)) ([22bcb64](https://github.com/MustardSeedNetworks/stem/commit/22bcb649f10b17231b57ec8d4d10e1d696064d8e))
* move the Windows smoke test off the required path, and record hangs ([#2556](https://github.com/MustardSeedNetworks/stem/issues/2556)) ([a8c1244](https://github.com/MustardSeedNetworks/stem/commit/a8c1244cf517ec4bcde8526d56f95438609f962c))


### Miscellaneous

* **deps:** write archives with the shared private-file call ([#2557](https://github.com/MustardSeedNetworks/stem/issues/2557)) ([b7e5bf2](https://github.com/MustardSeedNetworks/stem/commit/b7e5bf2275cefb92afae56529e2c8f89cc4ae187)), closes [#2555](https://github.com/MustardSeedNetworks/stem/issues/2555)

## [0.53.1](https://github.com/MustardSeedNetworks/stem/compare/v0.53.0...v0.53.1) (2026-12-22)


### Bug Fixes

* **auth:** write the service data directory with the service's trust ([#2510](https://github.com/MustardSeedNetworks/stem/issues/2510)) ([b31b6f6](https://github.com/MustardSeedNetworks/stem/commit/b31b6f6a24f3f09922efc52fede41ab615db13e9))
* **dataplane:** take a trial's rate over the time it was sending ([#2540](https://github.com/MustardSeedNetworks/stem/issues/2540)) ([7a59d4e](https://github.com/MustardSeedNetworks/stem/commit/7a59d4e02ef1112f6f2b53ae0baccd752655ad92)), closes [#2537](https://github.com/MustardSeedNetworks/stem/issues/2537)
* **dataplane:** time a frame's round trip on one clock ([#2526](https://github.com/MustardSeedNetworks/stem/issues/2526)) ([e7d3d75](https://github.com/MustardSeedNetworks/stem/commit/e7d3d7568d2a8ac6c7bd9710d3c03a0ffd778939))
* **dataplane:** time every frame of a trial, not the first 10,000 ([#2539](https://github.com/MustardSeedNetworks/stem/issues/2539)) ([98d4ab3](https://github.com/MustardSeedNetworks/stem/commit/98d4ab33c100a0a6f85ab91cd2fa25e538c8fb43)), closes [#2529](https://github.com/MustardSeedNetworks/stem/issues/2529)
* **mef:** send the frame size the operator selected ([#2538](https://github.com/MustardSeedNetworks/stem/issues/2538)) ([1de1225](https://github.com/MustardSeedNetworks/stem/commit/1de1225f1b0e88a8efb7ab22af36c4489fd5f636)), closes [#2532](https://github.com/MustardSeedNetworks/stem/issues/2532)
* **support:** use the shared redactor for support-bundle JSON ([#2524](https://github.com/MustardSeedNetworks/stem/issues/2524)) ([7fea308](https://github.com/MustardSeedNetworks/stem/commit/7fea308d5fd3fb078967f5591a7f331506127d77)), closes [#2517](https://github.com/MustardSeedNetworks/stem/issues/2517)


### Tests

* **e2e:** run every test module between two real daemons ([#2497](https://github.com/MustardSeedNetworks/stem/issues/2497)) ([031ebb6](https://github.com/MustardSeedNetworks/stem/commit/031ebb6083aed840a839870fb9493ecafe85ec85))
* **e2e:** switch theme through the OS setting, not under the app ([#2548](https://github.com/MustardSeedNetworks/stem/issues/2548)) ([2953354](https://github.com/MustardSeedNetworks/stem/commit/295335442acea73d6677b84f65f84bb521f1000e))
* **ui:** check the shell and route help in Vitest instead of a browser ([#2507](https://github.com/MustardSeedNetworks/stem/issues/2507)) ([004fea0](https://github.com/MustardSeedNetworks/stem/commit/004fea0cad6f6a685725c87c7cb2eaee6f87520d))


### Continuous Integration

* stop the Windows removal hang from blocking merges ([#2528](https://github.com/MustardSeedNetworks/stem/issues/2528)) ([a0ce9e5](https://github.com/MustardSeedNetworks/stem/commit/a0ce9e54d05a64beda2d701dd6469b57add782e2))
* **ui:** gate stem's UI on the shared controls and scale (UI-C-GATE-STEM) ([#2481](https://github.com/MustardSeedNetworks/stem/issues/2481)) ([3012e07](https://github.com/MustardSeedNetworks/stem/commit/3012e079a68bf85d6abbcf44d627c05e1d0816d9))

## [0.53.0](https://github.com/MustardSeedNetworks/stem/compare/v0.52.1...v0.53.0) (2026-12-22)


### ⚠ BREAKING CHANGES

* **certify:** TestResultResponse.success is replaced by verdict, and `stem test` exits 2 when a run finishes without a verdict.
* **cli:** an in-place `stem update` from 0.52.x rolls back, because the old updater's health check cannot read the new descriptor. Upgrade that one hop with the package manager or installer; `stem update` works from then on.
* update.json, the settings route and the update CLI flags take a mode; setup/complete requires updates.

### Features

* **auth:** bind TOTP enrolment to the session that began it (roots v0.66.0) ([#2465](https://github.com/MustardSeedNetworks/stem/issues/2465)) ([95ae6e4](https://github.com/MustardSeedNetworks/stem/commit/95ae6e4007e17834f02c79db4233b6ce75ed8b26))
* **auth:** change the password from a signed-in session (STEM-PASSWD) ([#2463](https://github.com/MustardSeedNetworks/stem/issues/2463)) ([9b66e6f](https://github.com/MustardSeedNetworks/stem/commit/9b66e6f78600023a3d61d8847962a4e6ceb24716))
* **auth:** configure passkeys from STEM_PUBLIC_ORIGIN (STEM-PUBLIC-ORIGIN) ([#2471](https://github.com/MustardSeedNetworks/stem/issues/2471)) ([4787125](https://github.com/MustardSeedNetworks/stem/commit/4787125874c5dcdc2dae279b68e25e71e722a124))
* **auth:** reset a forgotten password with a passkey (STEM-RECOVERY) ([#2469](https://github.com/MustardSeedNetworks/stem/issues/2469)) ([164f357](https://github.com/MustardSeedNetworks/stem/commit/164f357a659f79505f4544b8cc2aad43dd02953c))
* **cli:** pin the daemon certificate and reload it without a restart (D-STEM-118, roots v0.67.0) ([#2457](https://github.com/MustardSeedNetworks/stem/issues/2457)) ([e73c9c5](https://github.com/MustardSeedNetworks/stem/commit/e73c9c5d8cf56baf0285cac5d66a9874f43240ef))
* first-run installers, update modes and the shared setup wizard (FR-F3, FR-STEM) ([#2423](https://github.com/MustardSeedNetworks/stem/issues/2423)) ([2bbe85f](https://github.com/MustardSeedNetworks/stem/commit/2bbe85f72766849516dd63cd97470ec67c616b02))
* **install:** open Stem from the app menu with stem open (LS-STEM) ([#2489](https://github.com/MustardSeedNetworks/stem/issues/2489)) ([de4184a](https://github.com/MustardSeedNetworks/stem/commit/de4184aad88d263ee864bf61b9556529c6f37462))
* **setup:** choose the role, interface and start at boot in the wizard ([#2505](https://github.com/MustardSeedNetworks/stem/issues/2505)) ([3250465](https://github.com/MustardSeedNetworks/stem/commit/325046518add16f97b060fd25107a427033b7050))
* **ui:** adopt the shared type and spacing scale (UI-C-STEM-1) ([#2476](https://github.com/MustardSeedNetworks/stem/issues/2476)) ([5ef463b](https://github.com/MustardSeedNetworks/stem/commit/5ef463b757e3bfd17e58abc30f5fb5dfed5d1a61))
* **ui:** move stem controls onto shared components (UI-C-STEM-2) ([#2482](https://github.com/MustardSeedNetworks/stem/issues/2482)) ([c0b16ac](https://github.com/MustardSeedNetworks/stem/commit/c0b16ac3937a0319bfb5781bcd794992630c400e))


### Bug Fixes

* **certify:** report a run passed only on an explicit pass ([#2509](https://github.com/MustardSeedNetworks/stem/issues/2509)) ([6e62ae8](https://github.com/MustardSeedNetworks/stem/commit/6e62ae8db304e1361a977542dc6d3ca4516a54cb))
* **dataplane:** one TX kick per burst (D-STEM-114, D-STEM-116) ([#2437](https://github.com/MustardSeedNetworks/stem/issues/2437)) ([f9ba590](https://github.com/MustardSeedNetworks/stem/commit/f9ba590de207254c5d3960d7b1248bbda24ebc1d))
* **setup:** point first-run and operator help at the web UI, not sudo (FR-STEM-3) ([#2493](https://github.com/MustardSeedNetworks/stem/issues/2493)) ([93db7fd](https://github.com/MustardSeedNetworks/stem/commit/93db7fd2a2978cfe4e2e1ede2a2ad656302c5375))
* **ui:** subscribe five config forms with useWatch (D-STEM-117) ([#2441](https://github.com/MustardSeedNetworks/stem/issues/2441)) ([1959549](https://github.com/MustardSeedNetworks/stem/commit/19595495391dfe3f60b08a575e71db5a3f37023b))
* **update:** an update pauses an idle reflector and starts it again ([#2499](https://github.com/MustardSeedNetworks/stem/issues/2499)) ([aa292ad](https://github.com/MustardSeedNetworks/stem/commit/aa292ad74e6e18b1a541213b6748602d220fa4e7)), closes [#2485](https://github.com/MustardSeedNetworks/stem/issues/2485)
* **update:** keep a waiting automatic update automatic ([#2513](https://github.com/MustardSeedNetworks/stem/issues/2513)) ([9221288](https://github.com/MustardSeedNetworks/stem/commit/9221288fa5d34f7706248bbdcaae38da7b1aca30)), closes [#2500](https://github.com/MustardSeedNetworks/stem/issues/2500)


### Code Refactoring

* **api:** serve and drain through roots httpserver (F-45) ([#2470](https://github.com/MustardSeedNetworks/stem/issues/2470)) ([317814b](https://github.com/MustardSeedNetworks/stem/commit/317814ba6a3093ccacd7dac12b11aebcb238a081))
* delete the unread config loaders and help catalog (D-STEM-121) ([#2459](https://github.com/MustardSeedNetworks/stem/issues/2459)) ([971b8e2](https://github.com/MustardSeedNetworks/stem/commit/971b8e277dd1a8bb49e5a3f8e3e77cb8aede3aa7))
* stop shipping a stem.yaml nobody reads (D-STEM-121) ([#2464](https://github.com/MustardSeedNetworks/stem/issues/2464)) ([0a8b2c9](https://github.com/MustardSeedNetworks/stem/commit/0a8b2c9d5af3b7057a8913b34430ca9af1e374f5))
* **ui:** use the shared TrustCertificate and i18n parity gate ([#2491](https://github.com/MustardSeedNetworks/stem/issues/2491)) ([2b999e5](https://github.com/MustardSeedNetworks/stem/commit/2b999e5fdfb91f58b4976d116a827acc6ace4df0)), closes [#2490](https://github.com/MustardSeedNetworks/stem/issues/2490)


### Continuous Integration

* adopt .github v1.23.2 (G-71) ([#2462](https://github.com/MustardSeedNetworks/stem/issues/2462)) ([d67eaf4](https://github.com/MustardSeedNetworks/stem/commit/d67eaf4e3a60819a7751ea2138c2b7cae648db34))
* **dataplane:** install libclang-rt-18-dev with the bounded apt-install (G-30) ([#2480](https://github.com/MustardSeedNetworks/stem/issues/2480)) ([182e23c](https://github.com/MustardSeedNetworks/stem/commit/182e23cc24e9ad695ad6b3db53647a5b8c1f59ff))
* lint the darwin and Windows trees and stop stale release PRs (G-68, G-69) ([#2461](https://github.com/MustardSeedNetworks/stem/issues/2461)) ([7a63777](https://github.com/MustardSeedNetworks/stem/commit/7a637779b65e349273aafdce7d25c68e735a6611))
* split Dataplane Safety into four legs, start e2e beside backend (G-70) ([#2466](https://github.com/MustardSeedNetworks/stem/issues/2466)) ([549b943](https://github.com/MustardSeedNetworks/stem/commit/549b943f993a4b674457fb7dff1d9508546a6d42))


### Miscellaneous

* **deps:** roots v0.69.0, with stem update on roots update.CLI ([#2486](https://github.com/MustardSeedNetworks/stem/issues/2486)) ([b883496](https://github.com/MustardSeedNetworks/stem/commit/b883496327b433626f13e58b090d1d7d603924b5)), closes [#2484](https://github.com/MustardSeedNetworks/stem/issues/2484)
* **deps:** update mustardseednetworks/.github action to v1.25.0 ([#2477](https://github.com/MustardSeedNetworks/stem/issues/2477)) ([a13b5cf](https://github.com/MustardSeedNetworks/stem/commit/a13b5cfd3228154b6fabd6ff93399608db280654))
* **deps:** update mustardseednetworks/.github action to v1.26.0 ([#2483](https://github.com/MustardSeedNetworks/stem/issues/2483)) ([f6a119d](https://github.com/MustardSeedNetworks/stem/commit/f6a119d1832281d2d91ef35084285777868ff7ac))
* **deps:** update mustardseednetworks/.github action to v1.27.0 ([#2487](https://github.com/MustardSeedNetworks/stem/issues/2487)) ([9f96951](https://github.com/MustardSeedNetworks/stem/commit/9f96951596512b3e215749e746270d4fc9b4afae))
* **deps:** update mustardseednetworks/.github action to v1.28.0 ([#2498](https://github.com/MustardSeedNetworks/stem/issues/2498)) ([6bd2829](https://github.com/MustardSeedNetworks/stem/commit/6bd2829dc1daad620905036af209987238acefd5))

## [0.52.1](https://github.com/MustardSeedNetworks/stem/compare/v0.52.0...v0.52.1) (2026-12-21)


### Bug Fixes

* **setup:** shared 503 when the setup code cannot be written ([#2396](https://github.com/MustardSeedNetworks/stem/issues/2396)) ([e772d24](https://github.com/MustardSeedNetworks/stem/commit/e772d24a63866bd3fe6ba30a9fb1027014d91b01))

## [0.52.0](https://github.com/MustardSeedNetworks/stem/compare/v0.51.0...v0.52.0) (2026-12-21)


### Features

* real IMIX and EMIX across dataplane, API, CLI and UI (D-STEM-109) ([#2432](https://github.com/MustardSeedNetworks/stem/issues/2432)) ([5dd47d2](https://github.com/MustardSeedNetworks/stem/commit/5dd47d2c5ed970bcf48913d9b1bcefe3d5760e8f))
* **reflector:** answer reflector frames in the kernel with XDP_TX ([#2419](https://github.com/MustardSeedNetworks/stem/issues/2419)) ([1239d60](https://github.com/MustardSeedNetworks/stem/commit/1239d60e0c5bd6e5bf28cd7ced842956c861081d))


### Bug Fixes

* **api:** write the /health/ready header once ([#2435](https://github.com/MustardSeedNetworks/stem/issues/2435)) ([ae32eed](https://github.com/MustardSeedNetworks/stem/commit/ae32eed4817536dc2c853a32939256e92e8fd6d3))
* **cli:** keep RFC 2544 frame sizes out of Y.1564 (D-STEM-115) ([#2425](https://github.com/MustardSeedNetworks/stem/issues/2425)) ([f9dcb99](https://github.com/MustardSeedNetworks/stem/commit/f9dcb998dfe354316cfe53480bc23c06b590a557))
* **dataplane:** jumbo frames on the test master's XDP path (D-STEM-108) ([#2428](https://github.com/MustardSeedNetworks/stem/issues/2428)) ([42cd944](https://github.com/MustardSeedNetworks/stem/commit/42cd9442074c0cd4314972fd801bea935693f810))
* **dataplane:** real latency percentiles from the samples (D-STEM-113) ([#2430](https://github.com/MustardSeedNetworks/stem/issues/2430)) ([d0a5a3c](https://github.com/MustardSeedNetworks/stem/commit/d0a5a3ce304e9b32b3cae52389af5f39b12427d3))
* **deps:** update frontend dependencies ([#2446](https://github.com/MustardSeedNetworks/stem/issues/2446)) ([84d0524](https://github.com/MustardSeedNetworks/stem/commit/84d05248eb2f5bd2dfe158cbb32694d62d51cbf2))


### Continuous Integration

* scan for secrets with the fleet's reusable gitleaks workflow ([#2439](https://github.com/MustardSeedNetworks/stem/issues/2439)) ([734b179](https://github.com/MustardSeedNetworks/stem/commit/734b179c34093aacbe42ba3e6783a9f94842b2ec))


### Miscellaneous

* **deps:** lock file maintenance ([#2454](https://github.com/MustardSeedNetworks/stem/issues/2454)) ([8bf1fd8](https://github.com/MustardSeedNetworks/stem/commit/8bf1fd8f0ea2c2b689fd25669ec4960e28f9781d))
* **deps:** update dependency zizmor to v1.33.1 ([#2447](https://github.com/MustardSeedNetworks/stem/issues/2447)) ([f569cca](https://github.com/MustardSeedNetworks/stem/commit/f569ccaeb61db91e662c5ffd3f44139680647a25))
* **deps:** update github actions ([#2445](https://github.com/MustardSeedNetworks/stem/issues/2445)) ([84f73c8](https://github.com/MustardSeedNetworks/stem/commit/84f73c8a76b0da5aae48e8bc2b81c4ed1371a427))
* **deps:** update golangci-lint to v2.16.0 ([#2448](https://github.com/MustardSeedNetworks/stem/issues/2448)) ([224f786](https://github.com/MustardSeedNetworks/stem/commit/224f786b5c3a69bfa3377b4efd464041b84a5c06))
* **deps:** update module github.com/golangci/golangci-lint/v2/cmd/golangci-lint to v2.16.0 ([#2449](https://github.com/MustardSeedNetworks/stem/issues/2449)) ([33450f1](https://github.com/MustardSeedNetworks/stem/commit/33450f15ff618f05f875c6564c13b6da5b24ff82))
* **deps:** update mustardseednetworks/.github action to v1.21.0 ([#2433](https://github.com/MustardSeedNetworks/stem/issues/2433)) ([34e6b24](https://github.com/MustardSeedNetworks/stem/commit/34e6b249375b448435a812bcb85274188d4d0f96))
* **deps:** update mustardseednetworks/.github action to v1.22.0 ([#2442](https://github.com/MustardSeedNetworks/stem/issues/2442)) ([cc5716f](https://github.com/MustardSeedNetworks/stem/commit/cc5716f4b8101629e027d92ddedfbe852e073517))
* **deps:** update pre-commit hook zizmorcore/zizmor-pre-commit to v1.33.1 ([#2451](https://github.com/MustardSeedNetworks/stem/issues/2451)) ([ef7c9f8](https://github.com/MustardSeedNetworks/stem/commit/ef7c9f8de8097b8bd2eb43f13efe2725f6f90fcb))

## [0.51.0](https://github.com/MustardSeedNetworks/stem/compare/v0.50.1...v0.51.0) (2026-12-20)


### Features

* adopt the shared roots mechanisms and the setup gate ([#2409](https://github.com/MustardSeedNetworks/stem/issues/2409)) ([d226eef](https://github.com/MustardSeedNetworks/stem/commit/d226eef98e267dfce71574917ded3be7edbbd3cd))
* list sibling Mustard Seed apps in the rail (SW-STEM) ([#2422](https://github.com/MustardSeedNetworks/stem/issues/2422)) ([150b728](https://github.com/MustardSeedNetworks/stem/commit/150b728d9309ccec300bc1e4e87e15bfb03fa31c))
* **reflector:** report the packet path and the XDP fallback reason ([#2397](https://github.com/MustardSeedNetworks/stem/issues/2397)) ([e0013a0](https://github.com/MustardSeedNetworks/stem/commit/e0013a0c7468a61651c3d11d09a22e7c1d2c02e6))
* **ui:** adopt the ui-shared shell kit (F-63, F-65, F-69, F-70) ([#2408](https://github.com/MustardSeedNetworks/stem/issues/2408)) ([08f653a](https://github.com/MustardSeedNetworks/stem/commit/08f653a544c35055f60deb47f53d72d84b8d7ab9))


### Bug Fixes

* **deps:** update dependency react-i18next to v18 ([#2071](https://github.com/MustardSeedNetworks/stem/issues/2071)) ([175ef1f](https://github.com/MustardSeedNetworks/stem/commit/175ef1f7333c6bf193eb5dbf85d194091460e668))
* **reflector:** reflect jumbo frames on every packet path (D-STEM-106) ([#2415](https://github.com/MustardSeedNetworks/stem/issues/2415)) ([cd6be6c](https://github.com/MustardSeedNetworks/stem/commit/cd6be6c679ce3d6f445de3296037ccef8d91fabc))


### Tests

* **ratelimit:** drive the bucket tests on the synctest clock ([#2412](https://github.com/MustardSeedNetworks/stem/issues/2412)) ([fed2dac](https://github.com/MustardSeedNetworks/stem/commit/fed2dac807f11627e96f248ecaa22444f957436e)), closes [#2411](https://github.com/MustardSeedNetworks/stem/issues/2411)


### Continuous Integration

* adopt .github v1.19.9 and drop the common:table. allowlist ([#2414](https://github.com/MustardSeedNetworks/stem/issues/2414)) ([1c0efc1](https://github.com/MustardSeedNetworks/stem/commit/1c0efc192315c898a0b10b3d3703cceb780c9ba3))
* adopt shared setup composites and repo-check tools ([#2405](https://github.com/MustardSeedNetworks/stem/issues/2405)) ([6c46774](https://github.com/MustardSeedNetworks/stem/commit/6c46774b9d1be4289bfdb8dc7262ce80bd6c2249))
* cancel PR runs only on push and warm main's caches ([#2418](https://github.com/MustardSeedNetworks/stem/issues/2418)) ([1a2efb1](https://github.com/MustardSeedNetworks/stem/commit/1a2efb160b2fec6cd4431e837aefafd8fef808ea))
* pin .github v1.19.8 ([#2410](https://github.com/MustardSeedNetworks/stem/issues/2410)) ([2f48fd7](https://github.com/MustardSeedNetworks/stem/commit/2f48fd7998941b2eef36c9299c7a6ac3b7bcea82))


### Miscellaneous

* delete dead backup/database code; fix restart E2E session race ([#2401](https://github.com/MustardSeedNetworks/stem/issues/2401)) ([ead186f](https://github.com/MustardSeedNetworks/stem/commit/ead186f3f4ca3ddf60eba570c1f3cabc77984bbd))
* **deps:** update mustardseednetworks/.github action to v1.19.11 ([#2403](https://github.com/MustardSeedNetworks/stem/issues/2403)) ([e09c14c](https://github.com/MustardSeedNetworks/stem/commit/e09c14c92193c4c28c1923d4bcb20d14ef0470b8))
* **deps:** update mustardseednetworks/.github action to v1.20.0 ([#2420](https://github.com/MustardSeedNetworks/stem/issues/2420)) ([eeb76d5](https://github.com/MustardSeedNetworks/stem/commit/eeb76d508ef46c0f6c0db162e9704a366bd331b7))

## [0.50.1](https://github.com/MustardSeedNetworks/stem/compare/v0.50.0...v0.50.1) (2026-12-19)


### Bug Fixes

* **deps:** update dependency i18next to v27 ([#2070](https://github.com/MustardSeedNetworks/stem/issues/2070)) ([e648113](https://github.com/MustardSeedNetworks/stem/commit/e648113ef440f0648ffcac9fd596e0d7f4476eee))


### Code Refactoring

* import roots instead of foundation ([#2399](https://github.com/MustardSeedNetworks/stem/issues/2399)) ([8bd1258](https://github.com/MustardSeedNetworks/stem/commit/8bd12582bd578851d0b73f8a8bd2386d6ab04c66)), closes [#2398](https://github.com/MustardSeedNetworks/stem/issues/2398)

## [0.50.0](https://github.com/MustardSeedNetworks/stem/compare/v0.49.0...v0.50.0) (2026-12-18)


### Features

* **setup:** serve the shared first-run and recovery contract ([#2382](https://github.com/MustardSeedNetworks/stem/issues/2382)) ([bec49bb](https://github.com/MustardSeedNetworks/stem/commit/bec49bba4e1100386061ff1b47756998e2604540))


### Bug Fixes

* **reflector:** block at real-time priority, place workers sanely, complete partial checksums ([#2387](https://github.com/MustardSeedNetworks/stem/issues/2387)) ([1898684](https://github.com/MustardSeedNetworks/stem/commit/1898684c667b7755bf135f28f3c60d203c147879))
* **update:** health-check a daemon whose setup is not finished ([#2378](https://github.com/MustardSeedNetworks/stem/issues/2378)) ([dc38afc](https://github.com/MustardSeedNetworks/stem/commit/dc38afc48e3cb6ec59a44dddfc55c027146878de)), closes [#2376](https://github.com/MustardSeedNetworks/stem/issues/2376)


### Code Refactoring

* **ui:** import shared components from the foundation package ([#2394](https://github.com/MustardSeedNetworks/stem/issues/2394)) ([efc0bb2](https://github.com/MustardSeedNetworks/stem/commit/efc0bb2f52b72300a47a8126656d048b34445ebc))


### Documentation

* **adr:** macOS reflector on BPF with Mach real-time workers (ADR-0015, proposed) ([#2390](https://github.com/MustardSeedNetworks/stem/issues/2390)) ([c854b77](https://github.com/MustardSeedNetworks/stem/commit/c854b77f26be3e8838dbb601d8ca309b383a0900))
* **adr:** reflector jitter findings and ADR-0014 XDP packet path ([#2380](https://github.com/MustardSeedNetworks/stem/issues/2380)) ([77af440](https://github.com/MustardSeedNetworks/stem/commit/77af440f656a21834d442b158da2ec9976228979))
* **adr:** the Windows reflector packet path (ADR-0016, proposed) ([#2391](https://github.com/MustardSeedNetworks/stem/issues/2391)) ([27ef152](https://github.com/MustardSeedNetworks/stem/commit/27ef152c4d709ffee3a592cdacc869b687fe3f87))


### Continuous Integration

* drop Semgrep and document the same-day release override ([#2375](https://github.com/MustardSeedNetworks/stem/issues/2375)) ([44f3fe0](https://github.com/MustardSeedNetworks/stem/commit/44f3fe08fbd8800ec544782847152c037a7bdec6)), closes [#2374](https://github.com/MustardSeedNetworks/stem/issues/2374)
* pin every .github ref to the v1.19.2 release ([#2384](https://github.com/MustardSeedNetworks/stem/issues/2384)) ([79db24c](https://github.com/MustardSeedNetworks/stem/commit/79db24cd484de109855a76d278e0feb31f704b42))
* run the output-escaping gate from the shared repo checks ([#2389](https://github.com/MustardSeedNetworks/stem/issues/2389)) ([1606d7e](https://github.com/MustardSeedNetworks/stem/commit/1606d7ed06a6922137ae4309c2d581b459be42f3))


### Miscellaneous

* **deps:** lock file maintenance ([#2293](https://github.com/MustardSeedNetworks/stem/issues/2293)) ([6bf1529](https://github.com/MustardSeedNetworks/stem/commit/6bf15291b9ee970f3080c576859c14d6ae0a5255))
* **deps:** update mustardseednetworks/.github action to v1.19.4 ([#2395](https://github.com/MustardSeedNetworks/stem/issues/2395)) ([ab97ff9](https://github.com/MustardSeedNetworks/stem/commit/ab97ff932a1c55240d25f02a3b1ec51c4291083e))

## [0.49.0](https://github.com/MustardSeedNetworks/stem/compare/v0.48.0...v0.49.0) (2026-12-17)


### Features

* **deps:** adopt foundation v0.55.0; certificate covers --host ([#2373](https://github.com/MustardSeedNetworks/stem/issues/2373)) ([e106d7b](https://github.com/MustardSeedNetworks/stem/commit/e106d7bde9883c7d82aea6da3f322984232d67db)), closes [#2371](https://github.com/MustardSeedNetworks/stem/issues/2371)


### Bug Fixes

* **ui:** approve interfaces in the web UI wherever Stem refuses one ([#2367](https://github.com/MustardSeedNetworks/stem/issues/2367)) ([a231d9e](https://github.com/MustardSeedNetworks/stem/commit/a231d9edca5104be7111818c4382b06009c59e37))


### Continuous Integration

* pull goreleaser-cross from the ghcr.io mirror ([#2370](https://github.com/MustardSeedNetworks/stem/issues/2370)) ([8158c23](https://github.com/MustardSeedNetworks/stem/commit/8158c233452f68224a23bdf0a9f72a903006056c))

## [0.48.0](https://github.com/MustardSeedNetworks/stem/compare/v0.47.0...v0.48.0) (2026-12-17)


### Features

* **auth:** adopt foundation v0.53.0 per-account session epoch ([#2365](https://github.com/MustardSeedNetworks/stem/issues/2365)) ([3c24b39](https://github.com/MustardSeedNetworks/stem/commit/3c24b39001ad35f3ca10ceda22a20dc5923a448e))
* **deps:** adopt foundation v0.54.0 shared mechanisms ([#2368](https://github.com/MustardSeedNetworks/stem/issues/2368)) ([e97fc9e](https://github.com/MustardSeedNetworks/stem/commit/e97fc9eab8a3c941ef10136fde9f3a4c4d80f826))
* **setup:** let the operator choose the administrator username ([#2302](https://github.com/MustardSeedNetworks/stem/issues/2302)) ([bd42669](https://github.com/MustardSeedNetworks/stem/commit/bd42669356ba2904759ec45fadc419f2b44b1515))
* **update:** adopt foundation pkg/update with a check opt-in and Install ([#2358](https://github.com/MustardSeedNetworks/stem/issues/2358)) ([316434a](https://github.com/MustardSeedNetworks/stem/commit/316434aaea845a98cb8dcb65ffed2b2ee77fc1b9))


### Code Refactoring

* **ui:** run passkey ceremonies through auth-ui webauthn ([#2363](https://github.com/MustardSeedNetworks/stem/issues/2363)) ([b8aca8c](https://github.com/MustardSeedNetworks/stem/commit/b8aca8c1fb5d56d881e60925587fc4f012357b02)), closes [#2362](https://github.com/MustardSeedNetworks/stem/issues/2362)


### Continuous Integration

* **hooks:** make pre-commit the only hook system and keep hooks fast ([#2345](https://github.com/MustardSeedNetworks/stem/issues/2345)) ([495e835](https://github.com/MustardSeedNetworks/stem/commit/495e8354fc66ee04df7a6006552148883ffe3c1f)), closes [#2339](https://github.com/MustardSeedNetworks/stem/issues/2339)
* **main:** delete Main Retry ([#2343](https://github.com/MustardSeedNetworks/stem/issues/2343)) ([a63dab4](https://github.com/MustardSeedNetworks/stem/commit/a63dab4733882ab2e16cf86253d22a081185c5d5)), closes [#2342](https://github.com/MustardSeedNetworks/stem/issues/2342)

## [0.47.0](https://github.com/MustardSeedNetworks/stem/compare/v0.46.0...v0.47.0) (2026-12-16)


### Features

* **setup:** show the exact host command for setup and recovery ([#2359](https://github.com/MustardSeedNetworks/stem/issues/2359)) ([c71c4d4](https://github.com/MustardSeedNetworks/stem/commit/c71c4d40afe1e73dd4ccb514678dd9f31972999c))

## [0.46.0](https://github.com/MustardSeedNetworks/stem/compare/v0.45.1...v0.46.0) (2026-12-16)


### Features

* **interfaces:** administrator approval of host interfaces from the ui ([#2350](https://github.com/MustardSeedNetworks/stem/issues/2350)) ([c4a5fa0](https://github.com/MustardSeedNetworks/stem/commit/c4a5fa08ec7e1e920a1a44944d2604e3eaf1f852))


### Documentation

* give every root command a web ui action or a reason it stays ([#2357](https://github.com/MustardSeedNetworks/stem/issues/2357)) ([fc8d960](https://github.com/MustardSeedNetworks/stem/commit/fc8d9606fb0a1560155870c92bbad9b1dac67351))


### Tests

* **e2e:** apply the CI-audit E2E triage ([#2348](https://github.com/MustardSeedNetworks/stem/issues/2348)) ([178250a](https://github.com/MustardSeedNetworks/stem/commit/178250a39e747ecdc96950f7bfe56140e74c6b95)), closes [#2338](https://github.com/MustardSeedNetworks/stem/issues/2338)


### Continuous Integration

* **checks:** run the Playwright pin check on every PR ([#2333](https://github.com/MustardSeedNetworks/stem/issues/2333)) ([7a76106](https://github.com/MustardSeedNetworks/stem/commit/7a76106e39f316c37747a1207e7f037d6af357b5)), closes [#2332](https://github.com/MustardSeedNetworks/stem/issues/2332)
* pin every .github ref to the v1.16.1 release ([#2352](https://github.com/MustardSeedNetworks/stem/issues/2352)) ([3c8afff](https://github.com/MustardSeedNetworks/stem/commit/3c8afff4885b39b9135ac4586d7e33c970d81256))
* **release:** release at most once a day and skip CodeQL/License on release PRs ([#2347](https://github.com/MustardSeedNetworks/stem/issues/2347)) ([29e9f2c](https://github.com/MustardSeedNetworks/stem/commit/29e9f2cc2e58026e73ab9d38c69abde8b9e53198))

## [0.45.1](https://github.com/MustardSeedNetworks/stem/compare/v0.45.0...v0.45.1) (2026-12-15)


### Bug Fixes

* **ci:** pass the App secrets to the merge-queue ejection guard ([#2328](https://github.com/MustardSeedNetworks/stem/issues/2328)) ([edc0389](https://github.com/MustardSeedNetworks/stem/commit/edc03893e6ef14419c0b22aef976a6f480975bb8))

## [0.45.0](https://github.com/MustardSeedNetworks/stem/compare/v0.44.0...v0.45.0) (2026-12-15)


### Features

* **ui:** trust Stem's certificate from the browser with a download ([#2331](https://github.com/MustardSeedNetworks/stem/issues/2331)) ([80e73e8](https://github.com/MustardSeedNetworks/stem/commit/80e73e8ac747db3300c82eb7484315de09f4dc78))

## [0.44.0](https://github.com/MustardSeedNetworks/stem/compare/v0.43.15...v0.44.0) (2026-12-15)


### Features

* **auth:** password step-up for host actions; restart from Settings ([#2329](https://github.com/MustardSeedNetworks/stem/issues/2329)) ([e1b0a51](https://github.com/MustardSeedNetworks/stem/commit/e1b0a51796ac81a40a06e12ff998f77bab6c74a5))


### Continuous Integration

* **gates:** run race and E2E on PRs that touch CI, E2E or shared UI ([#2335](https://github.com/MustardSeedNetworks/stem/issues/2335)) ([a1edb93](https://github.com/MustardSeedNetworks/stem/commit/a1edb9377c2125fff15db000bf604aeb5d23026e)), closes [#2334](https://github.com/MustardSeedNetworks/stem/issues/2334)

## [0.43.15](https://github.com/MustardSeedNetworks/stem/compare/v0.43.14...v0.43.15) (2026-12-15)


### Miscellaneous

* **deps:** update dependency vite to v8.4.2 ([#2324](https://github.com/MustardSeedNetworks/stem/issues/2324)) ([378b620](https://github.com/MustardSeedNetworks/stem/commit/378b620a25482eed74fc543099a227db38b678a7))

## [0.43.14](https://github.com/MustardSeedNetworks/stem/compare/v0.43.13...v0.43.14) (2026-12-15)


### Bug Fixes

* **deps:** update dependency valibot to v1.6.0 ([#2322](https://github.com/MustardSeedNetworks/stem/issues/2322)) ([8df3b85](https://github.com/MustardSeedNetworks/stem/commit/8df3b85ede25dc10508d38f30c1a203b41b1ca08))

## [0.43.13](https://github.com/MustardSeedNetworks/stem/compare/v0.43.12...v0.43.13) (2026-12-15)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.89.0 ([#2320](https://github.com/MustardSeedNetworks/stem/issues/2320)) ([aa4057e](https://github.com/MustardSeedNetworks/stem/commit/aa4057e60fefd4836962d8a0d3b2cf95279cfb11))
* **deps:** update dependency react-hook-form to v7.93.0 ([#2321](https://github.com/MustardSeedNetworks/stem/issues/2321)) ([e33eca8](https://github.com/MustardSeedNetworks/stem/commit/e33eca8a9c7ad69922acfa95fb23b69767c6e632))


### Miscellaneous

* **deps:** update pre-commit hook koalaman/shellcheck-precommit to v0.12.0 ([#2318](https://github.com/MustardSeedNetworks/stem/issues/2318)) ([ef09478](https://github.com/MustardSeedNetworks/stem/commit/ef0947892babf54b31232b48aa8d5a20708b18ae))

## [0.43.12](https://github.com/MustardSeedNetworks/stem/compare/v0.43.11...v0.43.12) (2026-12-15)


### Miscellaneous

* **deps:** update node.js to v26.15.0 ([#2316](https://github.com/MustardSeedNetworks/stem/issues/2316)) ([c31abf2](https://github.com/MustardSeedNetworks/stem/commit/c31abf27d3d540744e081a0529bb10f63488c411))

## [0.43.11](https://github.com/MustardSeedNetworks/stem/compare/v0.43.10...v0.43.11) (2026-12-15)


### Miscellaneous

* **deps:** update dependency lint-staged to v17.7.0 ([#2314](https://github.com/MustardSeedNetworks/stem/issues/2314)) ([70b0e80](https://github.com/MustardSeedNetworks/stem/commit/70b0e809b4091ed190f8cc7a9866b078ed67b1ef))

## [0.43.10](https://github.com/MustardSeedNetworks/stem/compare/v0.43.9...v0.43.10) (2026-12-15)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.108.6 ([#2311](https://github.com/MustardSeedNetworks/stem/issues/2311)) ([be1714a](https://github.com/MustardSeedNetworks/stem/commit/be1714a534d445c991906bcea40ef5df8ef3b2c7))
* **deps:** update fontsource monorepo ([#2313](https://github.com/MustardSeedNetworks/stem/issues/2313)) ([37f7830](https://github.com/MustardSeedNetworks/stem/commit/37f78309d3f418d4f5302e155c6c51ce73903c73))

## [0.43.9](https://github.com/MustardSeedNetworks/stem/compare/v0.43.8...v0.43.9) (2026-12-15)


### Miscellaneous

* **deps:** update goreleaser/goreleaser-cross docker tag to v1.27.3-6-v2.20.5 ([#2309](https://github.com/MustardSeedNetworks/stem/issues/2309)) ([56de49b](https://github.com/MustardSeedNetworks/stem/commit/56de49b155d4116883eb14f9aab70b9f96df4527))

## [0.43.8](https://github.com/MustardSeedNetworks/stem/compare/v0.43.7...v0.43.8) (2026-12-15)


### Miscellaneous

* **deps:** update dependency js-yaml to v5.5.1 ([#2306](https://github.com/MustardSeedNetworks/stem/issues/2306)) ([052b2a9](https://github.com/MustardSeedNetworks/stem/commit/052b2a97162ccd7319f5db8670e576f6126c44dd))
* **deps:** update dependency undici to v8.14.1 ([#2308](https://github.com/MustardSeedNetworks/stem/issues/2308)) ([e161009](https://github.com/MustardSeedNetworks/stem/commit/e1610090052462fd4134b788c7c3051748d1907a))

## [0.43.7](https://github.com/MustardSeedNetworks/stem/compare/v0.43.6...v0.43.7) (2026-12-15)


### Miscellaneous

* **deps:** update dependency @biomejs/biome to v2.6.10 ([#2295](https://github.com/MustardSeedNetworks/stem/issues/2295)) ([64e80d9](https://github.com/MustardSeedNetworks/stem/commit/64e80d91eeeaa56fcca49b09ec14488230a391c2))

## [0.43.6](https://github.com/MustardSeedNetworks/stem/compare/v0.43.5...v0.43.6) (2026-12-14)


### Bug Fixes

* **reflector:** recover from link down and interface re-create ([#2298](https://github.com/MustardSeedNetworks/stem/issues/2298)) ([249197e](https://github.com/MustardSeedNetworks/stem/commit/249197e74640028c234f24fe084cae7e5dca37be)), closes [#2297](https://github.com/MustardSeedNetworks/stem/issues/2297)


### Tests

* **e2e:** click every control on every page; a disabled Run says why ([#2301](https://github.com/MustardSeedNetworks/stem/issues/2301)) ([e8c8c51](https://github.com/MustardSeedNetworks/stem/commit/e8c8c51f9eff2679edae78588cd9507afec681e7))

## [0.43.5](https://github.com/MustardSeedNetworks/stem/compare/v0.43.4...v0.43.5) (2026-12-11)


### Miscellaneous

* **deps:** update dependency @babel/core to v8.1.5 ([#2291](https://github.com/MustardSeedNetworks/stem/issues/2291)) ([4452f8f](https://github.com/MustardSeedNetworks/stem/commit/4452f8f9c274d5106dc22916ab19fe3806b13d5e))
* **deps:** update module golang.org/x/net to v0.64.0 [security] ([#2296](https://github.com/MustardSeedNetworks/stem/issues/2296)) ([a63d009](https://github.com/MustardSeedNetworks/stem/commit/a63d0097cc92189b3be52c0eef0500ce2416816f))

## [0.43.4](https://github.com/MustardSeedNetworks/stem/compare/v0.43.3...v0.43.4) (2026-12-09)


### Bug Fixes

* **deps:** bump foundation to v0.42.2 (truststore untrusted-cert removal) ([#2289](https://github.com/MustardSeedNetworks/stem/issues/2289)) ([9835275](https://github.com/MustardSeedNetworks/stem/commit/98352751e47c4151fcc21adb8a1a5be16ef7367e))


### Miscellaneous

* **deps:** lock file maintenance ([#2215](https://github.com/MustardSeedNetworks/stem/issues/2215)) ([76ba675](https://github.com/MustardSeedNetworks/stem/commit/76ba675e481c941deabffce0ff9038e4e8700b18))
* **deps:** update frontend toolchain ([#2259](https://github.com/MustardSeedNetworks/stem/issues/2259)) ([22a68a7](https://github.com/MustardSeedNetworks/stem/commit/22a68a79098a17161b0a06108758e8d2a1eebd6d))

## [0.43.3](https://github.com/MustardSeedNetworks/stem/compare/v0.43.2...v0.43.3) (2026-12-09)


### Bug Fixes

* **ci:** fail the release unless it builds with the go.mod Go version ([#2284](https://github.com/MustardSeedNetworks/stem/issues/2284)) ([#2285](https://github.com/MustardSeedNetworks/stem/issues/2285)) ([903c136](https://github.com/MustardSeedNetworks/stem/commit/903c136f56632347a9ba58c300e07744f208e174))


### Miscellaneous

* **deps:** update dependency @vitejs/plugin-react to v6.3.1 ([#2287](https://github.com/MustardSeedNetworks/stem/issues/2287)) ([eb79528](https://github.com/MustardSeedNetworks/stem/commit/eb795287a34c14e166ed6d9a97b2a5da6414bdbd))

## [0.43.2](https://github.com/MustardSeedNetworks/stem/compare/v0.43.1...v0.43.2) (2026-12-09)


### Bug Fixes

* **deps:** move to Go 1.27.5 for stdlib CVE-2026-97047 / CVE-2026-97044 ([#2280](https://github.com/MustardSeedNetworks/stem/issues/2280)) ([#2281](https://github.com/MustardSeedNetworks/stem/issues/2281)) ([52f0036](https://github.com/MustardSeedNetworks/stem/commit/52f00366513c3c5044b7feb759dfb8e5b6c4a068))
* **deps:** update dependency lucide-react to v1.86.0 ([#2282](https://github.com/MustardSeedNetworks/stem/issues/2282)) ([0812abf](https://github.com/MustardSeedNetworks/stem/commit/0812abf0ca516f8d3c895d373438e6a27bfddd99))

## [0.43.1](https://github.com/MustardSeedNetworks/stem/compare/v0.43.0...v0.43.1) (2026-12-09)


### Bug Fixes

* **auth:** refuse the local CLI credential from the session cookie ([#2278](https://github.com/MustardSeedNetworks/stem/issues/2278)) ([11bf8fa](https://github.com/MustardSeedNetworks/stem/commit/11bf8fab87d529352b7ead5c501aa8ba9320b822)), closes [#2277](https://github.com/MustardSeedNetworks/stem/issues/2277)


### Code Refactoring

* **logging:** redact through foundation pkg/redact ([#2272](https://github.com/MustardSeedNetworks/stem/issues/2272)) ([3dda541](https://github.com/MustardSeedNetworks/stem/commit/3dda5410beb3f52134843c2cc05b7025472cad62)), closes [#2265](https://github.com/MustardSeedNetworks/stem/issues/2265)

## [0.43.0](https://github.com/MustardSeedNetworks/stem/compare/v0.42.7...v0.43.0) (2026-12-09)


### ⚠ BREAKING CHANGES

* **auth:** STEM_JWT_SECRET is no longer read and its presence stops the daemon from starting; sessions end on restart and last at most 12 hours.

### Features

* **auth:** adopt foundation pkg/session for sessions and CLI login ([#2264](https://github.com/MustardSeedNetworks/stem/issues/2264)) ([1c09c8a](https://github.com/MustardSeedNetworks/stem/commit/1c09c8ac9b8b8cf2e56e5bca5b8f502037c14dc8)), closes [#2257](https://github.com/MustardSeedNetworks/stem/issues/2257)


### Miscellaneous

* **deps:** update actions/setup-node action to v7.2.0 ([#2275](https://github.com/MustardSeedNetworks/stem/issues/2275)) ([3bce506](https://github.com/MustardSeedNetworks/stem/commit/3bce506b8e2f1db39b2686fb6af3fa7ac130e8ca))

## [0.42.7](https://github.com/MustardSeedNetworks/stem/compare/v0.42.6...v0.42.7) (2026-12-09)


### Code Refactoring

* **api:** rate limiting and client address from foundation ([#2271](https://github.com/MustardSeedNetworks/stem/issues/2271)) ([92f222f](https://github.com/MustardSeedNetworks/stem/commit/92f222fa7537db1422feb095bfdfaa8cffb86c2f))

## [0.42.6](https://github.com/MustardSeedNetworks/stem/compare/v0.42.5...v0.42.6) (2026-12-09)


### Bug Fixes

* **deps:** update dependency tailwind-merge to v3.7.3 ([#2268](https://github.com/MustardSeedNetworks/stem/issues/2268)) ([b31948f](https://github.com/MustardSeedNetworks/stem/commit/b31948fc208cfeafa2c6da7f96e002a847b4cb8b))


### Continuous Integration

* **checks:** run the shared repo checks from .github (G-21) ([#2262](https://github.com/MustardSeedNetworks/stem/issues/2262)) ([765de38](https://github.com/MustardSeedNetworks/stem/commit/765de383d0b562a799428104656eccf2f0d0b118))

## [0.42.5](https://github.com/MustardSeedNetworks/stem/compare/v0.42.4...v0.42.5) (2026-12-09)


### Miscellaneous

* **deps:** adopt foundation v0.38.0 and apierr.WriteJSON ([#2266](https://github.com/MustardSeedNetworks/stem/issues/2266)) ([7d0dc04](https://github.com/MustardSeedNetworks/stem/commit/7d0dc0461585b2f500e4cf1b1bd50307b52f4fc3)), closes [#2263](https://github.com/MustardSeedNetworks/stem/issues/2263)
* **deps:** update dependency @chromatic-com/storybook to v5.6.1 ([#2258](https://github.com/MustardSeedNetworks/stem/issues/2258)) ([823292d](https://github.com/MustardSeedNetworks/stem/commit/823292da390ee2da75b78733c20a0ee9ff7ef594))
* **deps:** update storybook monorepo to v10.6.10 ([#2260](https://github.com/MustardSeedNetworks/stem/issues/2260)) ([46f2c20](https://github.com/MustardSeedNetworks/stem/commit/46f2c20f4d95c465f2d1486bec0b5f5be7c02691))

## [0.42.4](https://github.com/MustardSeedNetworks/stem/compare/v0.42.3...v0.42.4) (2026-12-08)


### Bug Fixes

* **api:** write every failure through foundation apierr with its reason and next step ([#2242](https://github.com/MustardSeedNetworks/stem/issues/2242)) ([7370d91](https://github.com/MustardSeedNetworks/stem/commit/7370d913722a3304cead86ed3e84fb5d465e0324))


### Miscellaneous

* **ui:** drop dead useAwaitThenable override for useActionError test ([#2256](https://github.com/MustardSeedNetworks/stem/issues/2256)) ([bb8bce1](https://github.com/MustardSeedNetworks/stem/commit/bb8bce116122fde8c8b3e61ca58e0f4f49ffd325))

## [0.42.3](https://github.com/MustardSeedNetworks/stem/compare/v0.42.2...v0.42.3) (2026-12-08)


### Code Refactoring

* **api:** serve /__version through foundation buildinfo and fingerprint via httpserver ([#2250](https://github.com/MustardSeedNetworks/stem/issues/2250)) ([447fd3d](https://github.com/MustardSeedNetworks/stem/commit/447fd3d54f7df74a85f5f6d30302599a70501e3f)), closes [#2249](https://github.com/MustardSeedNetworks/stem/issues/2249)


### Miscellaneous

* **deps:** go mod tidy after the foundation bump ([#2253](https://github.com/MustardSeedNetworks/stem/issues/2253)) ([da7c118](https://github.com/MustardSeedNetworks/stem/commit/da7c118c93ed625ab6aa42d02318b460db6cceda)), closes [#2252](https://github.com/MustardSeedNetworks/stem/issues/2252)

## [0.42.2](https://github.com/MustardSeedNetworks/stem/compare/v0.42.1...v0.42.2) (2026-12-08)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.85.0 ([#2230](https://github.com/MustardSeedNetworks/stem/issues/2230)) ([ec7bb80](https://github.com/MustardSeedNetworks/stem/commit/ec7bb80fa6606b9e63d580f235593de809b50b06))
* **install-ca:** remove the root that was trusted, and trust only stem's own certificate ([#2244](https://github.com/MustardSeedNetworks/stem/issues/2244)) ([a888741](https://github.com/MustardSeedNetworks/stem/commit/a888741ae2ecdbff125a217a7d3efa8fb0e6cfc5))


### Documentation

* add make pr-check for the pr-body pre-check ([#2101](https://github.com/MustardSeedNetworks/stem/issues/2101)) ([af1d0b8](https://github.com/MustardSeedNetworks/stem/commit/af1d0b8668b41b89987d24cc77e986ea844f7b1b))

## [0.42.1](https://github.com/MustardSeedNetworks/stem/compare/v0.42.0...v0.42.1) (2026-12-08)


### Bug Fixes

* **deps:** update dependency tailwind-merge to v3.7.2 ([#2246](https://github.com/MustardSeedNetworks/stem/issues/2246)) ([cb12a33](https://github.com/MustardSeedNetworks/stem/commit/cb12a33eda1960bcab92ae06283ddc733b3d53e0))
* **deps:** update frontend toolchain ([#2063](https://github.com/MustardSeedNetworks/stem/issues/2063)) ([c4320b8](https://github.com/MustardSeedNetworks/stem/commit/c4320b89045fd02a8d9232c0f4827e762d97a75f))
* **deps:** update go dependencies ([#2247](https://github.com/MustardSeedNetworks/stem/issues/2247)) ([ed29c3d](https://github.com/MustardSeedNetworks/stem/commit/ed29c3d778ae52576e936579ed4b1c99f2920d20))

## [0.42.0](https://github.com/MustardSeedNetworks/stem/compare/v0.41.14...v0.42.0) (2026-12-07)


### Features

* **ui:** show every failed action's reason and next step ([#2237](https://github.com/MustardSeedNetworks/stem/issues/2237)) ([3a372ec](https://github.com/MustardSeedNetworks/stem/commit/3a372ec0edcf42c34ae2e46d52a81ef7986d13f8))


### Bug Fixes

* **ci:** run the merge-queue ejection guard on merge_group ([#2243](https://github.com/MustardSeedNetworks/stem/issues/2243)) ([5d28bdf](https://github.com/MustardSeedNetworks/stem/commit/5d28bdf9f81f765942f1f2d7f69cb468d8a72496)), closes [#2238](https://github.com/MustardSeedNetworks/stem/issues/2238)

## [0.41.14](https://github.com/MustardSeedNetworks/stem/compare/v0.41.13...v0.41.14) (2026-12-07)


### Bug Fixes

* **deps:** update dependency immer to v11.2.14 ([#2231](https://github.com/MustardSeedNetworks/stem/issues/2231)) ([b02eb62](https://github.com/MustardSeedNetworks/stem/commit/b02eb62007fb46f3deb726ffb52fc0edef78b4f7))


### Miscellaneous

* **deps:** update node.js to v26.14.0 ([#2233](https://github.com/MustardSeedNetworks/stem/issues/2233)) ([b24d841](https://github.com/MustardSeedNetworks/stem/commit/b24d841def4fcfae15808787107a6063295d538d))

## [0.41.13](https://github.com/MustardSeedNetworks/stem/compare/v0.41.12...v0.41.13) (2026-12-06)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.84.0 ([#2227](https://github.com/MustardSeedNetworks/stem/issues/2227)) ([264bbac](https://github.com/MustardSeedNetworks/stem/commit/264bbac56a78bccffd7389043c519642832e4cef))


### Miscellaneous

* **deps:** update commitlint monorepo to v21.3.0 ([#2228](https://github.com/MustardSeedNetworks/stem/issues/2228)) ([c3968c0](https://github.com/MustardSeedNetworks/stem/commit/c3968c02dcea4cb09bb7a00f692820f025c592dc))

## [0.41.12](https://github.com/MustardSeedNetworks/stem/compare/v0.41.11...v0.41.12) (2026-12-05)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.83.0 ([#2224](https://github.com/MustardSeedNetworks/stem/issues/2224)) ([c1a98d9](https://github.com/MustardSeedNetworks/stem/commit/c1a98d945fe41508a5221c75b8b92c9dea536dd1))

## [0.41.11](https://github.com/MustardSeedNetworks/stem/compare/v0.41.10...v0.41.11) (2026-12-05)


### Miscellaneous

* **deps:** update dependency lint-staged to v17.6.3 ([#2223](https://github.com/MustardSeedNetworks/stem/issues/2223)) ([9bc1740](https://github.com/MustardSeedNetworks/stem/commit/9bc174079193432a4552dd0135c1b8471eee30c7))
* **deps:** update dependency undici to v8.14.0 ([#2222](https://github.com/MustardSeedNetworks/stem/issues/2222)) ([ef3827b](https://github.com/MustardSeedNetworks/stem/commit/ef3827baa8686d6364acea0ce99500cb2a9075de))

## [0.41.10](https://github.com/MustardSeedNetworks/stem/compare/v0.41.9...v0.41.10) (2026-12-05)


### Miscellaneous

* **deps:** update dependency @babel/core to v8.1.4 ([#2220](https://github.com/MustardSeedNetworks/stem/issues/2220)) ([d75bfab](https://github.com/MustardSeedNetworks/stem/commit/d75bfabc3ba6f024d54fcc6bb9451dcf9070456b))
* **deps:** update dependency @rolldown/plugin-babel to v0.3.2 ([#2221](https://github.com/MustardSeedNetworks/stem/issues/2221)) ([8f15e4d](https://github.com/MustardSeedNetworks/stem/commit/8f15e4d87c3fa5a783034d3506e446a6cc590b4f))
* **deps:** update dependency postcss to v8.5.34 ([#2218](https://github.com/MustardSeedNetworks/stem/issues/2218)) ([5f6322c](https://github.com/MustardSeedNetworks/stem/commit/5f6322c84b319eb77b68d1e9f088dfd5687791ec))

## [0.41.9](https://github.com/MustardSeedNetworks/stem/compare/v0.41.8...v0.41.9) (2026-12-04)


### Bug Fixes

* **deps:** update dependency immer to v11.2.13 ([#2214](https://github.com/MustardSeedNetworks/stem/issues/2214)) ([acde6b2](https://github.com/MustardSeedNetworks/stem/commit/acde6b252bef7abf082991280e7788acee3c879c))
* **deps:** update dependency lucide-react to v1.82.0 ([#2217](https://github.com/MustardSeedNetworks/stem/issues/2217)) ([09f646b](https://github.com/MustardSeedNetworks/stem/commit/09f646bde4e9718a944c4e94fa0042de0a069d92))

## [0.41.8](https://github.com/MustardSeedNetworks/stem/compare/v0.41.7...v0.41.8) (2026-12-03)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.81.0 ([#2211](https://github.com/MustardSeedNetworks/stem/issues/2211)) ([dcd0909](https://github.com/MustardSeedNetworks/stem/commit/dcd09095697df1a292a43dacd90dc0e3995f6693))


### Miscellaneous

* **deps:** lock file maintenance ([#2212](https://github.com/MustardSeedNetworks/stem/issues/2212)) ([ae02697](https://github.com/MustardSeedNetworks/stem/commit/ae02697da1dd17591269bbe8f83cf855cdcc50b9))

## [0.41.7](https://github.com/MustardSeedNetworks/stem/compare/v0.41.6...v0.41.7) (2026-12-03)


### Miscellaneous

* **deps:** lock file maintenance ([#2210](https://github.com/MustardSeedNetworks/stem/issues/2210)) ([ff88e94](https://github.com/MustardSeedNetworks/stem/commit/ff88e94a4a794b3785685debf8f94380004c3ea2))
* **deps:** update github actions ([#2197](https://github.com/MustardSeedNetworks/stem/issues/2197)) ([64cec9f](https://github.com/MustardSeedNetworks/stem/commit/64cec9f00e7f606ef1e9638676cce2fe8605b924))

## [0.41.6](https://github.com/MustardSeedNetworks/stem/compare/v0.41.5...v0.41.6) (2026-12-02)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.80.0 ([#2206](https://github.com/MustardSeedNetworks/stem/issues/2206)) ([6b3f02a](https://github.com/MustardSeedNetworks/stem/commit/6b3f02a0c57b9c51c2f3858ab582ff30dc520889))


### Miscellaneous

* **deps:** update storybook monorepo to v10.6.9 ([#2207](https://github.com/MustardSeedNetworks/stem/issues/2207)) ([7b5097b](https://github.com/MustardSeedNetworks/stem/commit/7b5097bb5649d106edb470406bb7b9dd58d3dc7f))

## [0.41.5](https://github.com/MustardSeedNetworks/stem/compare/v0.41.4...v0.41.5) (2026-12-02)


### Miscellaneous

* **deps:** lock file maintenance ([#2203](https://github.com/MustardSeedNetworks/stem/issues/2203)) ([99917e2](https://github.com/MustardSeedNetworks/stem/commit/99917e22c52e2d3819ca2abc701429c9e8a9cf33))
* **deps:** lock file maintenance ([#2205](https://github.com/MustardSeedNetworks/stem/issues/2205)) ([a703e87](https://github.com/MustardSeedNetworks/stem/commit/a703e8721cd8706edd7bb744f71b1de62351f5ec))

## [0.41.4](https://github.com/MustardSeedNetworks/stem/compare/v0.41.3...v0.41.4) (2026-12-02)


### Miscellaneous

* **deps:** lock file maintenance ([#2201](https://github.com/MustardSeedNetworks/stem/issues/2201)) ([1803879](https://github.com/MustardSeedNetworks/stem/commit/18038795c8ac57340bc59aa82e62179044d9bf6b))

## [0.41.3](https://github.com/MustardSeedNetworks/stem/compare/v0.41.2...v0.41.3) (2026-12-02)


### Bug Fixes

* **deps:** update dependency react-router to v8.5.3 ([#2198](https://github.com/MustardSeedNetworks/stem/issues/2198)) ([441b023](https://github.com/MustardSeedNetworks/stem/commit/441b023548e0b2894b3d0d5ec734c215d03f24d2))


### Miscellaneous

* **deps:** update dependency rollup-plugin-visualizer to v7.3.0 ([#2199](https://github.com/MustardSeedNetworks/stem/issues/2199)) ([0974978](https://github.com/MustardSeedNetworks/stem/commit/09749784ac591d83f31cce2df43b703530574d24))

## [0.41.2](https://github.com/MustardSeedNetworks/stem/compare/v0.41.1...v0.41.2) (2026-12-02)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.79.0 ([#2194](https://github.com/MustardSeedNetworks/stem/issues/2194)) ([956deac](https://github.com/MustardSeedNetworks/stem/commit/956deacf42c53c01b68ef81e2325115b907ba3c6))


### Miscellaneous

* **deps:** update dependency fast-uri to v4.2.4 ([#2196](https://github.com/MustardSeedNetworks/stem/issues/2196)) ([c59c190](https://github.com/MustardSeedNetworks/stem/commit/c59c19078c0b60832af6f6d6cf99628c600f5f05))

## [0.41.1](https://github.com/MustardSeedNetworks/stem/compare/v0.41.0...v0.41.1) (2026-12-01)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.108.4 ([#2191](https://github.com/MustardSeedNetworks/stem/issues/2191)) ([f60f0a7](https://github.com/MustardSeedNetworks/stem/commit/f60f0a74796e56884edd63ba7e148db1bf186642))


### Miscellaneous

* **deps:** lock file maintenance ([#2192](https://github.com/MustardSeedNetworks/stem/issues/2192)) ([586eb84](https://github.com/MustardSeedNetworks/stem/commit/586eb84d781eed77d44833fc7b3ecd3b95d51070))

## [0.41.0](https://github.com/MustardSeedNetworks/stem/compare/v0.40.1...v0.41.0) (2026-11-30)


### Features

* **installer:** offer to trust stem's certificate during install ([#2190](https://github.com/MustardSeedNetworks/stem/issues/2190)) ([0620ac9](https://github.com/MustardSeedNetworks/stem/commit/0620ac9d029dd3dac2aabbb86cf44c2ef16de7bf))


### Miscellaneous

* **deps:** lock file maintenance ([#2186](https://github.com/MustardSeedNetworks/stem/issues/2186)) ([004bc73](https://github.com/MustardSeedNetworks/stem/commit/004bc73c0813af383c9b20abd05355ae860f9c6b))

## [0.40.1](https://github.com/MustardSeedNetworks/stem/compare/v0.40.0...v0.40.1) (2026-11-30)


### Bug Fixes

* **install-ca:** find the installed certificate from any directory ([#2185](https://github.com/MustardSeedNetworks/stem/issues/2185)) ([6f2f5bf](https://github.com/MustardSeedNetworks/stem/commit/6f2f5bf56dcbcfe98943c9592445789bc5b7d08b)), closes [#2184](https://github.com/MustardSeedNetworks/stem/issues/2184)

## [0.40.0](https://github.com/MustardSeedNetworks/stem/compare/v0.39.0...v0.40.0) (2026-11-30)


### Features

* **ui:** plain module names, Results, role-aware rail, Account in Settings ([#2182](https://github.com/MustardSeedNetworks/stem/issues/2182)) ([b5cafe4](https://github.com/MustardSeedNetworks/stem/commit/b5cafe4d5cd0463856a1d6bba2494a8416be1980))


### Miscellaneous

* **deps:** lock file maintenance ([#2129](https://github.com/MustardSeedNetworks/stem/issues/2129)) ([99355ac](https://github.com/MustardSeedNetworks/stem/commit/99355acd5a5af7fc1c4cea9911f7a5996b1989d4))

## [0.39.0](https://github.com/MustardSeedNetworks/stem/compare/v0.38.2...v0.39.0) (2026-11-30)


### Features

* **ui:** configure and run each test on its module page ([#2179](https://github.com/MustardSeedNetworks/stem/issues/2179)) ([4f3b8e8](https://github.com/MustardSeedNetworks/stem/commit/4f3b8e81d72191fff757d1d616c2184523617a0f))


### Bug Fixes

* **deps:** update dependency lucide-react to v1.78.0 ([#2180](https://github.com/MustardSeedNetworks/stem/issues/2180)) ([970ef82](https://github.com/MustardSeedNetworks/stem/commit/970ef8294cddd01f896e6c7305d0e831867f4dec))

## [0.38.2](https://github.com/MustardSeedNetworks/stem/compare/v0.38.1...v0.38.2) (2026-11-29)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.108.3 ([#2175](https://github.com/MustardSeedNetworks/stem/issues/2175)) ([ba39d4f](https://github.com/MustardSeedNetworks/stem/commit/ba39d4f6f200b3b9dbe7821c3ccab6676c907545))

## [0.38.1](https://github.com/MustardSeedNetworks/stem/compare/v0.38.0...v0.38.1) (2026-11-29)


### Bug Fixes

* **deps:** update module modernc.org/sqlite to v1.63.0 ([#2173](https://github.com/MustardSeedNetworks/stem/issues/2173)) ([d347bd1](https://github.com/MustardSeedNetworks/stem/commit/d347bd16b2262a8c8c58cd49c1998ebbd4ab514d))


### Miscellaneous

* **deps:** update dependency lint-staged to v17.6.2 ([#2172](https://github.com/MustardSeedNetworks/stem/issues/2172)) ([d61c508](https://github.com/MustardSeedNetworks/stem/commit/d61c508d02878875a42aa8a07c420748624b4006))

## [0.38.0](https://github.com/MustardSeedNetworks/stem/compare/v0.37.4...v0.38.0) (2026-11-29)


### ⚠ BREAKING CHANGES

* **auth:** STEM_AUTH_USERNAME and STEM_AUTH_PASSWORD are no longer read. An install whose account is already in the credential store is unaffected; one without comes up unclaimed and is set up in the browser with the setup code or with `stem setup`.

### Features

* **auth:** setup code and stem setup replace the environment password ([#2170](https://github.com/MustardSeedNetworks/stem/issues/2170)) ([3b29097](https://github.com/MustardSeedNetworks/stem/commit/3b290976f7f42adef7a36f3687cc6e87ff67051e)), closes [#2169](https://github.com/MustardSeedNetworks/stem/issues/2169)


### Bug Fixes

* **auth:** adopt foundation lockout, totp, policy and authlog ([#2168](https://github.com/MustardSeedNetworks/stem/issues/2168)) ([7d7c060](https://github.com/MustardSeedNetworks/stem/commit/7d7c060b517a23d55fd047f16b1909fa64796263)), closes [#2167](https://github.com/MustardSeedNetworks/stem/issues/2167)

## [0.37.4](https://github.com/MustardSeedNetworks/stem/compare/v0.37.3...v0.37.4) (2026-11-28)


### Bug Fixes

* **auth:** keep the TOTP secret and passkeys across a restart ([#2166](https://github.com/MustardSeedNetworks/stem/issues/2166)) ([df17a66](https://github.com/MustardSeedNetworks/stem/commit/df17a66fef2c54f2de218cf16776d8d317ae9822))
* **auth:** opt-in HIBP and admin login lockout ([#2160](https://github.com/MustardSeedNetworks/stem/issues/2160)) ([0457912](https://github.com/MustardSeedNetworks/stem/commit/0457912f2f57f70de6fa13f2533f1b02a16c18a0)), closes [#2159](https://github.com/MustardSeedNetworks/stem/issues/2159)

## [0.37.3](https://github.com/MustardSeedNetworks/stem/compare/v0.37.2...v0.37.3) (2026-11-28)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.108.2 ([#2162](https://github.com/MustardSeedNetworks/stem/issues/2162)) ([5297204](https://github.com/MustardSeedNetworks/stem/commit/5297204a123545836268d6084722b3ec455c7971))


### Miscellaneous

* **deps:** update github actions ([#2161](https://github.com/MustardSeedNetworks/stem/issues/2161)) ([b2fa2ad](https://github.com/MustardSeedNetworks/stem/commit/b2fa2ad0f323bbda00356cc54195232ad6851009))

## [0.37.2](https://github.com/MustardSeedNetworks/stem/compare/v0.37.1...v0.37.2) (2026-11-28)


### Bug Fixes

* **update:** stop and start the Windows service around the binary swap ([#2155](https://github.com/MustardSeedNetworks/stem/issues/2155)) ([53d488d](https://github.com/MustardSeedNetworks/stem/commit/53d488db84deb87d2a31d0d56da698b5c53acb06)), closes [#2086](https://github.com/MustardSeedNetworks/stem/issues/2086)


### Miscellaneous

* **deps:** update dependency @babel/core to v8.1.3 ([#2157](https://github.com/MustardSeedNetworks/stem/issues/2157)) ([fecf6e1](https://github.com/MustardSeedNetworks/stem/commit/fecf6e184832547216f20e51eda3b5478919089b))
* **deps:** update dependency undici to v8.13.1 ([#2158](https://github.com/MustardSeedNetworks/stem/issues/2158)) ([bf3ce7a](https://github.com/MustardSeedNetworks/stem/commit/bf3ce7a631096a0588e2e0945789e18c47691787))

## [0.37.1](https://github.com/MustardSeedNetworks/stem/compare/v0.37.0...v0.37.1) (2026-11-27)


### Bug Fixes

* **ui:** re-copy the shared set for the tooltip escape fix ([#2152](https://github.com/MustardSeedNetworks/stem/issues/2152)) ([d57831f](https://github.com/MustardSeedNetworks/stem/commit/d57831ff470acaae84bdd95707cc498932f422e5))

## [0.37.0](https://github.com/MustardSeedNetworks/stem/compare/v0.36.0...v0.37.0) (2026-11-27)


### Features

* add windows installer and service ([#2087](https://github.com/MustardSeedNetworks/stem/issues/2087)) ([7fc0b76](https://github.com/MustardSeedNetworks/stem/commit/7fc0b76e2224e7893a6b9955c19a288f4f8651dd)), closes [#2085](https://github.com/MustardSeedNetworks/stem/issues/2085)


### Code Refactoring

* **auth:** hash and verify passwords with foundation pkg/password ([#1854](https://github.com/MustardSeedNetworks/stem/issues/1854)) ([4164b48](https://github.com/MustardSeedNetworks/stem/commit/4164b48fa23d8971f752f7a16639d64e4d241447)), closes [#1827](https://github.com/MustardSeedNetworks/stem/issues/1827)

## [0.36.0](https://github.com/MustardSeedNetworks/stem/compare/v0.35.3...v0.36.0) (2026-11-27)


### Features

* **ui:** adopt the typed rail status vocabulary and foundation v0.15.6 ([#2149](https://github.com/MustardSeedNetworks/stem/issues/2149)) ([65207db](https://github.com/MustardSeedNetworks/stem/commit/65207db0e02bc68fc5895f280ab3a16616aaf837)), closes [#2148](https://github.com/MustardSeedNetworks/stem/issues/2148)


### Bug Fixes

* **ui:** warn when a test-host stall could explain a Y.1564 delay ([#1853](https://github.com/MustardSeedNetworks/stem/issues/1853)) ([f99cf9b](https://github.com/MustardSeedNetworks/stem/commit/f99cf9b9d9888abafeeb41aedc348ed4e59c8713)), closes [#1852](https://github.com/MustardSeedNetworks/stem/issues/1852)

## [0.35.3](https://github.com/MustardSeedNetworks/stem/compare/v0.35.2...v0.35.3) (2026-11-27)


### Bug Fixes

* **logging:** validate Luhn before redacting card-number digit runs ([#2146](https://github.com/MustardSeedNetworks/stem/issues/2146)) ([db80b3e](https://github.com/MustardSeedNetworks/stem/commit/db80b3e9271a9eb1c0f5f3c046ae74563552f34e)), closes [#2144](https://github.com/MustardSeedNetworks/stem/issues/2144)


### Continuous Integration

* **dataplane:** size the apt install to the download and skip recommends ([#2147](https://github.com/MustardSeedNetworks/stem/issues/2147)) ([677b5a1](https://github.com/MustardSeedNetworks/stem/commit/677b5a1e8b9fd86f49027185916bd1613e75d0d3)), closes [#2145](https://github.com/MustardSeedNetworks/stem/issues/2145)


### Miscellaneous

* **deps:** update dependency undici to v8.13.0 ([#2142](https://github.com/MustardSeedNetworks/stem/issues/2142)) ([c5eb005](https://github.com/MustardSeedNetworks/stem/commit/c5eb00599e5aac596782f1a8f2d098cd04b885fc))

## [0.35.2](https://github.com/MustardSeedNetworks/stem/compare/v0.35.1...v0.35.2) (2026-11-27)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.77.0 ([#2138](https://github.com/MustardSeedNetworks/stem/issues/2138)) ([3ab7849](https://github.com/MustardSeedNetworks/stem/commit/3ab7849c901c99a187d9e1caaff1596de950c67d))


### Miscellaneous

* **deps:** update markdownlint to v0.24.2 ([#2140](https://github.com/MustardSeedNetworks/stem/issues/2140)) ([5085d4b](https://github.com/MustardSeedNetworks/stem/commit/5085d4b45d6def8bf7124fd581c03929807fc3ee))
* **deps:** update storybook monorepo to v10.6.8 ([#2141](https://github.com/MustardSeedNetworks/stem/issues/2141)) ([1c300b8](https://github.com/MustardSeedNetworks/stem/commit/1c300b845a83d756f912b4611b83fa8187339884))

## [0.35.1](https://github.com/MustardSeedNetworks/stem/compare/v0.35.0...v0.35.1) (2026-11-27)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.108.1 ([#2135](https://github.com/MustardSeedNetworks/stem/issues/2135)) ([ee33ca8](https://github.com/MustardSeedNetworks/stem/commit/ee33ca8f417e7ae386301495672eae56d049b203))
* **deps:** update dependency tailwind-merge to v3.7.1 ([#2137](https://github.com/MustardSeedNetworks/stem/issues/2137)) ([644c2c9](https://github.com/MustardSeedNetworks/stem/commit/644c2c9a75c05016e3d9b79842beb2e7894c949b))
* **ui:** re-copy shared set and type the resize observer stub ([#2134](https://github.com/MustardSeedNetworks/stem/issues/2134)) ([4991ac7](https://github.com/MustardSeedNetworks/stem/commit/4991ac7849462be73c143f1f55daad9eb80411eb))


### Miscellaneous

* **deps:** update github actions ([#2130](https://github.com/MustardSeedNetworks/stem/issues/2130)) ([a0e4f67](https://github.com/MustardSeedNetworks/stem/commit/a0e4f67f3db19fd590f5e2761895e9433eacd750))

## [0.35.0](https://github.com/MustardSeedNetworks/stem/compare/v0.34.8...v0.35.0) (2026-11-26)


### Features

* **ui:** adopt the shared page components (UI-STEM-29) ([#2123](https://github.com/MustardSeedNetworks/stem/issues/2123)) ([a59aca3](https://github.com/MustardSeedNetworks/stem/commit/a59aca3459bccc93c2aed51057941d13aa663382))


### Bug Fixes

* **deps:** update dependency lucide-react to v1.76.0 ([#2131](https://github.com/MustardSeedNetworks/stem/issues/2131)) ([8e479f4](https://github.com/MustardSeedNetworks/stem/commit/8e479f470cf21f44578c407c6f68ef46874422f4))

## [0.34.8](https://github.com/MustardSeedNetworks/stem/compare/v0.34.7...v0.34.8) (2026-11-26)


### Bug Fixes

* **deps:** update dependency react-router to v8.5.2 ([#2124](https://github.com/MustardSeedNetworks/stem/issues/2124)) ([2f1076f](https://github.com/MustardSeedNetworks/stem/commit/2f1076fe901cacc8ce6b967c1cb3a94a828c88e4))


### Miscellaneous

* **deps:** lock file maintenance ([#2126](https://github.com/MustardSeedNetworks/stem/issues/2126)) ([6810fbe](https://github.com/MustardSeedNetworks/stem/commit/6810fbee6da51c113dbbbd608b8cd9970264cddb))
* **deps:** update actions/create-github-app-token action to v3.4.0 ([#2125](https://github.com/MustardSeedNetworks/stem/issues/2125)) ([5f744dd](https://github.com/MustardSeedNetworks/stem/commit/5f744dde135756c703d0f9c4e234f985743c673d))

## [0.34.7](https://github.com/MustardSeedNetworks/stem/compare/v0.34.6...v0.34.7) (2026-11-25)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.75.0 ([#2115](https://github.com/MustardSeedNetworks/stem/issues/2115)) ([433ce0c](https://github.com/MustardSeedNetworks/stem/commit/433ce0c3413d38ac74c40c166b6503e64647ce00))


### Miscellaneous

* **deps:** lock file maintenance ([#2112](https://github.com/MustardSeedNetworks/stem/issues/2112)) ([56f82a5](https://github.com/MustardSeedNetworks/stem/commit/56f82a591808ecbbda595985daa0b64bce715b68))
* **deps:** update dependency @rolldown/plugin-babel to v0.3.1 ([#2025](https://github.com/MustardSeedNetworks/stem/issues/2025)) ([8532286](https://github.com/MustardSeedNetworks/stem/commit/853228600d77204de6a828e0c6436a4ba4486624))

## [0.34.6](https://github.com/MustardSeedNetworks/stem/compare/v0.34.5...v0.34.6) (2026-11-25)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.108.0 ([#2120](https://github.com/MustardSeedNetworks/stem/issues/2120)) ([568884d](https://github.com/MustardSeedNetworks/stem/commit/568884da245b5c6076b0827ceae5449123158558))
* **deps:** update dependency i18next-browser-languagedetector to v8.3.1 ([#2118](https://github.com/MustardSeedNetworks/stem/issues/2118)) ([b62577a](https://github.com/MustardSeedNetworks/stem/commit/b62577a46543df89df5c40c275fc398f77485b33))

## [0.34.5](https://github.com/MustardSeedNetworks/stem/compare/v0.34.4...v0.34.5) (2026-11-25)


### Bug Fixes

* **deps:** update module github.com/mustardseednetworks/foundation to v0.14.10 ([#2114](https://github.com/MustardSeedNetworks/stem/issues/2114)) ([5f45000](https://github.com/MustardSeedNetworks/stem/commit/5f45000f365216edab4ee9e4f78eb5046503be08))


### Miscellaneous

* **deps:** update npm to v12.2.3 ([#2117](https://github.com/MustardSeedNetworks/stem/issues/2117)) ([a0d73ae](https://github.com/MustardSeedNetworks/stem/commit/a0d73ae9120ff08b2d1d8f014969b960d2159930))

## [0.34.4](https://github.com/MustardSeedNetworks/stem/compare/v0.34.3...v0.34.4) (2026-11-24)


### Miscellaneous

* **deps:** update actions/setup-go action to v7.1.0 ([#2111](https://github.com/MustardSeedNetworks/stem/issues/2111)) ([b7684e4](https://github.com/MustardSeedNetworks/stem/commit/b7684e4c3d24e513864e36bc8dccf3fc965301ee))
* **deps:** update dependency axe-core to v4.14.1 ([#2110](https://github.com/MustardSeedNetworks/stem/issues/2110)) ([e192387](https://github.com/MustardSeedNetworks/stem/commit/e19238742c1a26418214771cd35b30c7a0ed7567))

## [0.34.3](https://github.com/MustardSeedNetworks/stem/compare/v0.34.2...v0.34.3) (2026-11-23)


### Miscellaneous

* **deps:** lock file maintenance ([#2108](https://github.com/MustardSeedNetworks/stem/issues/2108)) ([f6374dd](https://github.com/MustardSeedNetworks/stem/commit/f6374ddb50816b0203a3445dd926a17dc32770a6))

## [0.34.2](https://github.com/MustardSeedNetworks/stem/compare/v0.34.1...v0.34.2) (2026-11-23)


### Miscellaneous

* **deps:** lock file maintenance ([#2107](https://github.com/MustardSeedNetworks/stem/issues/2107)) ([2e9251e](https://github.com/MustardSeedNetworks/stem/commit/2e9251e5109bf40f39ee150a2e5ce5c607a28ed6))
* **deps:** update dependency lint-staged to v17.6.1 ([#2105](https://github.com/MustardSeedNetworks/stem/issues/2105)) ([374a8ca](https://github.com/MustardSeedNetworks/stem/commit/374a8ca89dbcc8cad62635f3a84e777c5f9281bc))

## [0.34.1](https://github.com/MustardSeedNetworks/stem/compare/v0.34.0...v0.34.1) (2026-11-22)


### Bug Fixes

* pin the run instance id in the dataplane-panic log test ([#2103](https://github.com/MustardSeedNetworks/stem/issues/2103)) ([ab1ab27](https://github.com/MustardSeedNetworks/stem/commit/ab1ab2747fd36ab016db3c5bbdbf7ebc1618c1c8)), closes [#2102](https://github.com/MustardSeedNetworks/stem/issues/2102)


### Continuous Integration

* run race and browser e2e in the merge queue only ([#2100](https://github.com/MustardSeedNetworks/stem/issues/2100)) ([fc4e486](https://github.com/MustardSeedNetworks/stem/commit/fc4e486b6c2b294d9af45cbefd9e0f883a539d5c)), closes [#2099](https://github.com/MustardSeedNetworks/stem/issues/2099)

## [0.34.0](https://github.com/MustardSeedNetworks/stem/compare/v0.33.1...v0.34.0) (2026-11-22)


### Features

* **release:** sign and notarize the macos pkg ([#2098](https://github.com/MustardSeedNetworks/stem/issues/2098)) ([57624bc](https://github.com/MustardSeedNetworks/stem/commit/57624bcc9ea9b9abcd58d32f0fbab9f6effc89ef))


### Miscellaneous

* **deps:** lock file maintenance ([#2095](https://github.com/MustardSeedNetworks/stem/issues/2095)) ([608a11f](https://github.com/MustardSeedNetworks/stem/commit/608a11f6c325356f4068ca2bfa16d6a2ee43a261))

## [0.33.1](https://github.com/MustardSeedNetworks/stem/compare/v0.33.0...v0.33.1) (2026-11-22)


### Miscellaneous

* **deps:** lock file maintenance ([#2092](https://github.com/MustardSeedNetworks/stem/issues/2092)) ([e4a8c05](https://github.com/MustardSeedNetworks/stem/commit/e4a8c0585e392594e6f55328049c49889438ae0c))
* **deps:** lock file maintenance ([#2094](https://github.com/MustardSeedNetworks/stem/issues/2094)) ([083b03d](https://github.com/MustardSeedNetworks/stem/commit/083b03dcf688e437ff4cdad49bc808270db0ec30))

## [0.33.0](https://github.com/MustardSeedNetworks/stem/compare/v0.32.59...v0.33.0) (2026-11-21)


### Features

* **cli:** add status, logs, support-bundle, backup and restore ([#2090](https://github.com/MustardSeedNetworks/stem/issues/2090)) ([1cbce77](https://github.com/MustardSeedNetworks/stem/commit/1cbce77817a249a94381805ba701574fb35983d4)), closes [#2084](https://github.com/MustardSeedNetworks/stem/issues/2084)
* **release:** ship a macos pkg from ci ([#2082](https://github.com/MustardSeedNetworks/stem/issues/2082)) ([41cdc07](https://github.com/MustardSeedNetworks/stem/commit/41cdc0723e163dbb2bda32abbc3aa6998af2ba29)), closes [#2081](https://github.com/MustardSeedNetworks/stem/issues/2081)

## [0.32.59](https://github.com/MustardSeedNetworks/stem/compare/v0.32.58...v0.32.59) (2026-11-21)


### Bug Fixes

* ship macos install scripts and emit auth.forbidden on denial ([#2077](https://github.com/MustardSeedNetworks/stem/issues/2077)) ([4f74702](https://github.com/MustardSeedNetworks/stem/commit/4f7470289cc704435db7e8c0c711b66e95b15d6a))
* **ui:** bring stem web UI to fleet parity ([#2078](https://github.com/MustardSeedNetworks/stem/issues/2078)) ([0e32154](https://github.com/MustardSeedNetworks/stem/commit/0e32154ef9f10ff9c2e4ea210371fc0dfe09966d)), closes [#2074](https://github.com/MustardSeedNetworks/stem/issues/2074)

## [0.32.58](https://github.com/MustardSeedNetworks/stem/compare/v0.32.57...v0.32.58) (2026-11-21)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.73.0 ([#2079](https://github.com/MustardSeedNetworks/stem/issues/2079)) ([3cf34e3](https://github.com/MustardSeedNetworks/stem/commit/3cf34e3dc25fe2e7e80e57323596a32d695c88c6))

## [0.32.57](https://github.com/MustardSeedNetworks/stem/compare/v0.32.56...v0.32.57) (2026-11-21)


### Bug Fixes

* **deps:** update dependency react-i18next to v17.1.13 ([#2035](https://github.com/MustardSeedNetworks/stem/issues/2035)) ([22f2193](https://github.com/MustardSeedNetworks/stem/commit/22f2193347e93a319d2f6332fda7d681c697642d))
* **deps:** update dependency zustand to v5.1.0 ([#2067](https://github.com/MustardSeedNetworks/stem/issues/2067)) ([5b29288](https://github.com/MustardSeedNetworks/stem/commit/5b29288a04afefd6f6ecfb1a0e6a32d7bd3fe2a0))
* **ui:** show product name on the login screen ([#2073](https://github.com/MustardSeedNetworks/stem/issues/2073)) ([525865f](https://github.com/MustardSeedNetworks/stem/commit/525865f3bf6032b2166eb4c5c531fdbf1f95a5a2))

## [0.32.56](https://github.com/MustardSeedNetworks/stem/compare/v0.32.55...v0.32.56) (2026-11-21)


### Bug Fixes

* **deps:** update dependency i18next to v26.7.2 ([#2029](https://github.com/MustardSeedNetworks/stem/issues/2029)) ([c0b9dc7](https://github.com/MustardSeedNetworks/stem/commit/c0b9dc73c6c837ee6c9ec7e39c329b461631b0a5))
* **deps:** update dependency react-hook-form to v7.92.0 ([#2066](https://github.com/MustardSeedNetworks/stem/issues/2066)) ([69d23c3](https://github.com/MustardSeedNetworks/stem/commit/69d23c37f0f82ac1666fccc6456b43764d98bec5))


### Miscellaneous

* **deps:** update dependency @vitejs/plugin-react to v6.3.0 ([#2065](https://github.com/MustardSeedNetworks/stem/issues/2065)) ([bc55ef3](https://github.com/MustardSeedNetworks/stem/commit/bc55ef35a53a222058acc340554f81fffdf718bc))

## [0.32.55](https://github.com/MustardSeedNetworks/stem/compare/v0.32.54...v0.32.55) (2026-11-21)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.107.1 ([#2034](https://github.com/MustardSeedNetworks/stem/issues/2034)) ([24cfba7](https://github.com/MustardSeedNetworks/stem/commit/24cfba7c21c8880a7b6bae2a8ad97eed485a39d0))
* **deps:** update dependency i18next-browser-languagedetector to v8.3.0 ([#2030](https://github.com/MustardSeedNetworks/stem/issues/2030)) ([efa99bf](https://github.com/MustardSeedNetworks/stem/commit/efa99bf1afaf0ea4de86973ef2cc74499303666d))
* **deps:** update dependency immer to v11.2.10 ([#2061](https://github.com/MustardSeedNetworks/stem/issues/2061)) ([af54baf](https://github.com/MustardSeedNetworks/stem/commit/af54baf87139e223f885f9a0ec87fa3f7cfbc65a))
* **deps:** update dependency lucide-react to v1.72.0 ([#2032](https://github.com/MustardSeedNetworks/stem/issues/2032)) ([b948338](https://github.com/MustardSeedNetworks/stem/commit/b948338240fcaa739f2e0a841248d88619695b41))


### Miscellaneous

* **deps:** lock file maintenance ([#2027](https://github.com/MustardSeedNetworks/stem/issues/2027)) ([fdeeac9](https://github.com/MustardSeedNetworks/stem/commit/fdeeac98a6b1d5f6c9c90d885d8392e2a0d91806))
* **deps:** update dependency @babel/core to v8.1.2 ([#2064](https://github.com/MustardSeedNetworks/stem/issues/2064)) ([5e4a834](https://github.com/MustardSeedNetworks/stem/commit/5e4a834e0bea4a4df382bb1c95cd02d505267235))

## [0.32.54](https://github.com/MustardSeedNetworks/stem/compare/v0.32.53...v0.32.54) (2026-11-21)


### Bug Fixes

* **deps:** update dependency @tailwindcss/postcss to v4.3.5 ([#2060](https://github.com/MustardSeedNetworks/stem/issues/2060)) ([65f831e](https://github.com/MustardSeedNetworks/stem/commit/65f831ea2cb02bac799a9c164d596b207dbb9768))


### Miscellaneous

* **deps:** update storybook monorepo to v10.6.7 ([#2058](https://github.com/MustardSeedNetworks/stem/issues/2058)) ([0ae90c8](https://github.com/MustardSeedNetworks/stem/commit/0ae90c8e68e6839b4eb64252f33722b655904874))

## [0.32.53](https://github.com/MustardSeedNetworks/stem/compare/v0.32.52...v0.32.53) (2026-11-21)


### Miscellaneous

* **deps:** update node toolchain ([#2055](https://github.com/MustardSeedNetworks/stem/issues/2055)) ([e2189ab](https://github.com/MustardSeedNetworks/stem/commit/e2189abe29e71d579ec5200f1e570b3d30411b49))
* **deps:** update pre-commit hook pre-commit/mirrors-clang-format to v23.1.5 ([#2057](https://github.com/MustardSeedNetworks/stem/issues/2057)) ([4608bf8](https://github.com/MustardSeedNetworks/stem/commit/4608bf83d6b72734224fe288b42fae445a2dcd9d))

## [0.32.52](https://github.com/MustardSeedNetworks/stem/compare/v0.32.51...v0.32.52) (2026-11-21)


### Miscellaneous

* **deps:** update github actions ([#2052](https://github.com/MustardSeedNetworks/stem/issues/2052)) ([a14f514](https://github.com/MustardSeedNetworks/stem/commit/a14f514fca3021fff564fa4868980cce1ecec3ec))
* **deps:** update markdownlint to v0.24.1 ([#2054](https://github.com/MustardSeedNetworks/stem/issues/2054)) ([fa15573](https://github.com/MustardSeedNetworks/stem/commit/fa155731e6bcf42af48ef3d14e022a431abf64fb))

## [0.32.51](https://github.com/MustardSeedNetworks/stem/compare/v0.32.50...v0.32.51) (2026-11-21)


### Miscellaneous

* **deps:** update dependency rollup-plugin-visualizer to v7.1.3 ([#2049](https://github.com/MustardSeedNetworks/stem/issues/2049)) ([6e48c56](https://github.com/MustardSeedNetworks/stem/commit/6e48c56a33939fc8b449611ede6a8d7cd5f33e1c))
* **deps:** update dependency undici to v8.12.4 ([#2051](https://github.com/MustardSeedNetworks/stem/issues/2051)) ([9d5cb98](https://github.com/MustardSeedNetworks/stem/commit/9d5cb986e11456edab0a492fdfc625df2da5d66e))

## [0.32.50](https://github.com/MustardSeedNetworks/stem/compare/v0.32.49...v0.32.50) (2026-11-21)


### Bug Fixes

* **cli:** make STEM_DATA_DIR the only place discovery looks ([#2043](https://github.com/MustardSeedNetworks/stem/issues/2043)) ([95a826b](https://github.com/MustardSeedNetworks/stem/commit/95a826bfbd14ab5f5e823504c6ac719fb99d1cfd)), closes [#2042](https://github.com/MustardSeedNetworks/stem/issues/2042)
* **deps:** update go dependencies ([#2031](https://github.com/MustardSeedNetworks/stem/issues/2031)) ([276d128](https://github.com/MustardSeedNetworks/stem/commit/276d1280fa191c8f1a5f6a0ac67cb11bd8b7a327))


### Miscellaneous

* **deps:** update dependency postcss to v8.5.33 ([#2048](https://github.com/MustardSeedNetworks/stem/issues/2048)) ([5ce5936](https://github.com/MustardSeedNetworks/stem/commit/5ce593687e38c0f4f2b78b06636a5f6ac269e9cc))

## [0.32.49](https://github.com/MustardSeedNetworks/stem/compare/v0.32.48...v0.32.49) (2026-11-20)


### Bug Fixes

* **deps:** move to go 1.27.4 and x/net v0.62.0, install clang-18 for 26.04 runners ([#2039](https://github.com/MustardSeedNetworks/stem/issues/2039)) ([83e31d1](https://github.com/MustardSeedNetworks/stem/commit/83e31d1817c07678c5dc3698a93a6df400955a99)), closes [#2044](https://github.com/MustardSeedNetworks/stem/issues/2044)
* **deps:** update module golang.org/x/crypto to v0.59.0 [security] ([#2041](https://github.com/MustardSeedNetworks/stem/issues/2041)) ([40555fe](https://github.com/MustardSeedNetworks/stem/commit/40555fe9216f47f0fa72d84fa8844fcf0bfe3316))

## [0.32.48](https://github.com/MustardSeedNetworks/stem/compare/v0.32.47...v0.32.48) (2026-11-06)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.65.0 ([#2028](https://github.com/MustardSeedNetworks/stem/issues/2028)) ([5ac4043](https://github.com/MustardSeedNetworks/stem/commit/5ac40431e47150d989adc5e699dde0366669f96e))


### Miscellaneous

* **deps:** update dependency @babel/core to v8.0.10 ([#2024](https://github.com/MustardSeedNetworks/stem/issues/2024)) ([25a9776](https://github.com/MustardSeedNetworks/stem/commit/25a97768bac4782aae46777d9c99f9d1d6852529))

## [0.32.47](https://github.com/MustardSeedNetworks/stem/compare/v0.32.46...v0.32.47) (2026-11-05)


### Bug Fixes

* **deps:** update dependency @hookform/resolvers to v6.0.2 ([#2016](https://github.com/MustardSeedNetworks/stem/issues/2016)) ([d82415a](https://github.com/MustardSeedNetworks/stem/commit/d82415a63185f779466fa4e0aab5f6cadbe4035f))
* **deps:** update dependency lucide-react to v1.64.0 ([#2022](https://github.com/MustardSeedNetworks/stem/issues/2022)) ([d4e22c2](https://github.com/MustardSeedNetworks/stem/commit/d4e22c27e076ff7d191c9c978bac30a975fd02b5))


### Miscellaneous

* **deps:** lock file maintenance ([#2020](https://github.com/MustardSeedNetworks/stem/issues/2020)) ([17b2dd5](https://github.com/MustardSeedNetworks/stem/commit/17b2dd5e501f25675389a37e03d9e74a8a3992b8))

## [0.32.46](https://github.com/MustardSeedNetworks/stem/compare/v0.32.45...v0.32.46) (2026-11-05)


### Bug Fixes

* **deps:** update module github.com/mustardseednetworks/foundation to v0.14.3 ([#2019](https://github.com/MustardSeedNetworks/stem/issues/2019)) ([c6ebc66](https://github.com/MustardSeedNetworks/stem/commit/c6ebc663b7ae67bcda852704e5885a53447993aa))


### Miscellaneous

* **deps:** update frontend toolchain ([#2018](https://github.com/MustardSeedNetworks/stem/issues/2018)) ([53dd2ab](https://github.com/MustardSeedNetworks/stem/commit/53dd2ab050aa2a22522a421cb40babb55b13577d))

## [0.32.45](https://github.com/MustardSeedNetworks/stem/compare/v0.32.44...v0.32.45) (2026-11-04)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.63.0 ([#2017](https://github.com/MustardSeedNetworks/stem/issues/2017)) ([f8fa732](https://github.com/MustardSeedNetworks/stem/commit/f8fa732f3ad4a7c4b20e522feec3eec76d93b1de))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.14.1 ([#2014](https://github.com/MustardSeedNetworks/stem/issues/2014)) ([639fd51](https://github.com/MustardSeedNetworks/stem/commit/639fd517bc17ee375ef0e15ebe0cb05f3409f289))

## [0.32.44](https://github.com/MustardSeedNetworks/stem/compare/v0.32.43...v0.32.44) (2026-11-04)


### Bug Fixes

* **deps:** update dependency react-router to v8.5.1 ([#2009](https://github.com/MustardSeedNetworks/stem/issues/2009)) ([5622b10](https://github.com/MustardSeedNetworks/stem/commit/5622b10030057cd8e48042f496608f06c5638682))


### Miscellaneous

* **deps:** lock file maintenance ([#2012](https://github.com/MustardSeedNetworks/stem/issues/2012)) ([877277f](https://github.com/MustardSeedNetworks/stem/commit/877277f1df4bb8278b5bb03d3840b6bbb704c5f9))
* **deps:** update storybook monorepo to v10.6.5 ([#2008](https://github.com/MustardSeedNetworks/stem/issues/2008)) ([f1a07fb](https://github.com/MustardSeedNetworks/stem/commit/f1a07fbd02dd2976d7d819560dd2c0119aa1c28c))

## [0.32.43](https://github.com/MustardSeedNetworks/stem/compare/v0.32.42...v0.32.43) (2026-11-04)


### Bug Fixes

* **deps:** update dependency @hookform/resolvers to v6.0.1 ([#2005](https://github.com/MustardSeedNetworks/stem/issues/2005)) ([5354e24](https://github.com/MustardSeedNetworks/stem/commit/5354e24721c70699552fa13cb81e958d65f898e6))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.14.0 ([#2011](https://github.com/MustardSeedNetworks/stem/issues/2011)) ([c3a4703](https://github.com/MustardSeedNetworks/stem/commit/c3a470396e3812dce490e9cb754f938c839d9b9d))


### Miscellaneous

* **deps:** update node.js to v26.13.0 ([#2010](https://github.com/MustardSeedNetworks/stem/issues/2010)) ([944a281](https://github.com/MustardSeedNetworks/stem/commit/944a281559247f2aaecd7ae8abfe5aa8f14bc49a))

## [0.32.42](https://github.com/MustardSeedNetworks/stem/compare/v0.32.41...v0.32.42) (2026-11-03)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.62.0 ([#2006](https://github.com/MustardSeedNetworks/stem/issues/2006)) ([f5d3c81](https://github.com/MustardSeedNetworks/stem/commit/f5d3c819af3f33f5fb34553386baba649efb7d68))


### Miscellaneous

* **deps:** lock file maintenance ([#2003](https://github.com/MustardSeedNetworks/stem/issues/2003)) ([ba60165](https://github.com/MustardSeedNetworks/stem/commit/ba6016545f91cdf9c38edcb1e91114e1dfcb2f90))

## [0.32.41](https://github.com/MustardSeedNetworks/stem/compare/v0.32.40...v0.32.41) (2026-11-03)


### Miscellaneous

* **deps:** lock file maintenance ([#2001](https://github.com/MustardSeedNetworks/stem/issues/2001)) ([ae7b5c3](https://github.com/MustardSeedNetworks/stem/commit/ae7b5c3b2c64500c6bd5fe2069ad62056567dead))
* **deps:** update dependency postcss to v8.5.32 ([#2000](https://github.com/MustardSeedNetworks/stem/issues/2000)) ([d12e9b8](https://github.com/MustardSeedNetworks/stem/commit/d12e9b87b3f7342c2de508c123fd938dd0d500e4))

## [0.32.40](https://github.com/MustardSeedNetworks/stem/compare/v0.32.39...v0.32.40) (2026-11-02)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.105.0 ([#1997](https://github.com/MustardSeedNetworks/stem/issues/1997)) ([2b98dde](https://github.com/MustardSeedNetworks/stem/commit/2b98dde5e08b6b6e7eb669bd5bcfc106224916cf))


### Miscellaneous

* **deps:** update storybook monorepo to v10.6.4 ([#1998](https://github.com/MustardSeedNetworks/stem/issues/1998)) ([eaf3150](https://github.com/MustardSeedNetworks/stem/commit/eaf31509200de99df0c866d8ec07ff3d59efe010))

## [0.32.39](https://github.com/MustardSeedNetworks/stem/compare/v0.32.38...v0.32.39) (2026-11-02)


### Bug Fixes

* **deps:** update dependency i18next-browser-languagedetector to v8.2.3 ([#1991](https://github.com/MustardSeedNetworks/stem/issues/1991)) ([70ede3d](https://github.com/MustardSeedNetworks/stem/commit/70ede3d0f6248c8fb0815896b152dd92989135ea))


### Miscellaneous

* **deps:** lock file maintenance ([#1996](https://github.com/MustardSeedNetworks/stem/issues/1996)) ([ac9c22b](https://github.com/MustardSeedNetworks/stem/commit/ac9c22bef46b4d1ef1adc54cee9656926cfb6d7e))

## [0.32.38](https://github.com/MustardSeedNetworks/stem/compare/v0.32.37...v0.32.38) (2026-11-01)


### Bug Fixes

* **deps:** update dependency i18next to v26.5.11 ([#1990](https://github.com/MustardSeedNetworks/stem/issues/1990)) ([1ee9cd1](https://github.com/MustardSeedNetworks/stem/commit/1ee9cd1250e81a855f0da724d96d11904d048678))
* **deps:** update dependency react-i18next to v17.1.9 ([#1992](https://github.com/MustardSeedNetworks/stem/issues/1992)) ([ef77414](https://github.com/MustardSeedNetworks/stem/commit/ef77414c411a1a4e333d31220406bf687c20ab2a))


### Miscellaneous

* **deps:** lock file maintenance ([#1988](https://github.com/MustardSeedNetworks/stem/issues/1988)) ([bda7e1c](https://github.com/MustardSeedNetworks/stem/commit/bda7e1cc243522f8480c5f086d37657d7a7f17a9))
* **deps:** lock file maintenance ([#1993](https://github.com/MustardSeedNetworks/stem/issues/1993)) ([8d9c028](https://github.com/MustardSeedNetworks/stem/commit/8d9c0289815648db7b2531f202885b1d1d2379ca))

## [0.32.37](https://github.com/MustardSeedNetworks/stem/compare/v0.32.36...v0.32.37) (2026-11-01)


### Miscellaneous

* **deps:** lock file maintenance ([#1985](https://github.com/MustardSeedNetworks/stem/issues/1985)) ([940a763](https://github.com/MustardSeedNetworks/stem/commit/940a76324d8d64ec06494f0ae7a635626b222bb4))
* **deps:** lock file maintenance ([#1987](https://github.com/MustardSeedNetworks/stem/issues/1987)) ([ef8c80f](https://github.com/MustardSeedNetworks/stem/commit/ef8c80f92d04b39017cb8ff60f376c6489294e5d))

## [0.32.36](https://github.com/MustardSeedNetworks/stem/compare/v0.32.35...v0.32.36) (2026-10-31)


### Bug Fixes

* **deps:** update dependency react-i18next to v17.1.8 ([#1982](https://github.com/MustardSeedNetworks/stem/issues/1982)) ([eb46cb4](https://github.com/MustardSeedNetworks/stem/commit/eb46cb4bfe945c142a09513fff71b09a9e1ab8d6))


### Miscellaneous

* **deps:** update dependency @biomejs/biome to v2.6.3 ([#1984](https://github.com/MustardSeedNetworks/stem/issues/1984)) ([8f14e99](https://github.com/MustardSeedNetworks/stem/commit/8f14e995643d9e954d51d9eb038d1f8c769721b1))

## [0.32.35](https://github.com/MustardSeedNetworks/stem/compare/v0.32.34...v0.32.35) (2026-10-31)


### Bug Fixes

* **deps:** update dependency i18next to v26.5.10 ([#1978](https://github.com/MustardSeedNetworks/stem/issues/1978)) ([f34e128](https://github.com/MustardSeedNetworks/stem/commit/f34e128d26a42ecc568ae81d61a45d1a1294e11c))
* **deps:** update dependency react-i18next to v17.1.7 ([#1979](https://github.com/MustardSeedNetworks/stem/issues/1979)) ([88bf5d9](https://github.com/MustardSeedNetworks/stem/commit/88bf5d96b7648e5be89bfc10e6d8548558a92445))


### Miscellaneous

* **deps:** lock file maintenance ([#1980](https://github.com/MustardSeedNetworks/stem/issues/1980)) ([e96c644](https://github.com/MustardSeedNetworks/stem/commit/e96c6442865a00a6505c044377e1fb4c4d9dba5a))

## [0.32.34](https://github.com/MustardSeedNetworks/stem/compare/v0.32.33...v0.32.34) (2026-10-31)


### Bug Fixes

* **deps:** update dependency i18next to v26.5.8 ([#1974](https://github.com/MustardSeedNetworks/stem/issues/1974)) ([f617351](https://github.com/MustardSeedNetworks/stem/commit/f6173516e927e8c9219be873e4afeb067dc6fa1f))
* **deps:** update dependency react-i18next to v17.1.6 ([#1975](https://github.com/MustardSeedNetworks/stem/issues/1975)) ([74ca3bb](https://github.com/MustardSeedNetworks/stem/commit/74ca3bbacc5149c08778ea98a9c3bf09d5e01d8d))


### Miscellaneous

* **deps:** lock file maintenance ([#1976](https://github.com/MustardSeedNetworks/stem/issues/1976)) ([a348bc9](https://github.com/MustardSeedNetworks/stem/commit/a348bc9868236709b5824803ce10f4d8b3499b22))

## [0.32.33](https://github.com/MustardSeedNetworks/stem/compare/v0.32.32...v0.32.33) (2026-10-31)


### Bug Fixes

* **deps:** update module github.com/mustardseednetworks/foundation to v0.13.16 ([#1971](https://github.com/MustardSeedNetworks/stem/issues/1971)) ([16cf08c](https://github.com/MustardSeedNetworks/stem/commit/16cf08c2355e7f817b2d3a90a4eda4957fa01263))


### Miscellaneous

* **deps:** lock file maintenance ([#1972](https://github.com/MustardSeedNetworks/stem/issues/1972)) ([be89649](https://github.com/MustardSeedNetworks/stem/commit/be896490e171d3bd1b44e097dd0f66fd1a64e458))

## [0.32.32](https://github.com/MustardSeedNetworks/stem/compare/v0.32.31...v0.32.32) (2026-10-31)


### Bug Fixes

* **deps:** update dependency i18next-browser-languagedetector to v8.2.2 ([#1963](https://github.com/MustardSeedNetworks/stem/issues/1963)) ([c77cc38](https://github.com/MustardSeedNetworks/stem/commit/c77cc38b52645607d02b6731a6eaf32450bfbf92))
* **deps:** update dependency react-hook-form to v7.91.0 ([#1967](https://github.com/MustardSeedNetworks/stem/issues/1967)) ([815898b](https://github.com/MustardSeedNetworks/stem/commit/815898be3e036140928a9550fc7656a3d85ac513))
* **deps:** update dependency react-i18next to v17.1.5 ([#1964](https://github.com/MustardSeedNetworks/stem/issues/1964)) ([eede24e](https://github.com/MustardSeedNetworks/stem/commit/eede24ea712470950ee076fd375c8d4181f9738d))


### Miscellaneous

* **deps:** lock file maintenance ([#1968](https://github.com/MustardSeedNetworks/stem/issues/1968)) ([d8cb1be](https://github.com/MustardSeedNetworks/stem/commit/d8cb1be487092f77b9aa2c18c2e65e890b42eec9))
* **deps:** update module github.com/securego/gosec/v2/cmd/gosec to v2.30.0 ([#1965](https://github.com/MustardSeedNetworks/stem/issues/1965)) ([1d76227](https://github.com/MustardSeedNetworks/stem/commit/1d76227750dfe8bcdddb9af959c2b6870b4535cf))
* **deps:** update securego/gosec action to v2.30.0 ([#1966](https://github.com/MustardSeedNetworks/stem/issues/1966)) ([2cb02e6](https://github.com/MustardSeedNetworks/stem/commit/2cb02e68c70d912dbafc3f345dd3e7a101dd8fa1))

## [0.32.31](https://github.com/MustardSeedNetworks/stem/compare/v0.32.30...v0.32.31) (2026-10-30)


### Bug Fixes

* **deps:** update dependency i18next to v26.5.7 ([#1962](https://github.com/MustardSeedNetworks/stem/issues/1962)) ([00f2f9a](https://github.com/MustardSeedNetworks/stem/commit/00f2f9a5cda5c5e702c0d2391149909c8a404074))


### Miscellaneous

* **deps:** update dependency @babel/core to v8.0.9 ([#1961](https://github.com/MustardSeedNetworks/stem/issues/1961)) ([fa186c8](https://github.com/MustardSeedNetworks/stem/commit/fa186c8c6c5223aca066129c5eea96d55587e550))

## [0.32.30](https://github.com/MustardSeedNetworks/stem/compare/v0.32.29...v0.32.30) (2026-10-30)


### Bug Fixes

* **deps:** update module github.com/mustardseednetworks/foundation to v0.13.15 ([#1959](https://github.com/MustardSeedNetworks/stem/issues/1959)) ([d51bb3a](https://github.com/MustardSeedNetworks/stem/commit/d51bb3a1a45e1c84e348101a6016e6eb3e7e7f86))

## [0.32.29](https://github.com/MustardSeedNetworks/stem/compare/v0.32.28...v0.32.29) (2026-10-30)


### Bug Fixes

* **deps:** update dependency i18next to v26.5.6 ([#1954](https://github.com/MustardSeedNetworks/stem/issues/1954)) ([08d3f51](https://github.com/MustardSeedNetworks/stem/commit/08d3f51226077f2c9d12adc26499eca7b752cbc9))
* **deps:** update dependency immer to v11.2.9 ([#1955](https://github.com/MustardSeedNetworks/stem/issues/1955)) ([b87b55b](https://github.com/MustardSeedNetworks/stem/commit/b87b55b51f0d99dff513dfccf49bc1e2b9345f28))
* **deps:** update dependency react-i18next to v17.1.3 ([#1956](https://github.com/MustardSeedNetworks/stem/issues/1956)) ([5aa9538](https://github.com/MustardSeedNetworks/stem/commit/5aa9538dcc4c4ccf086ec435adc0b374118afac3))


### Miscellaneous

* **deps:** lock file maintenance ([#1957](https://github.com/MustardSeedNetworks/stem/issues/1957)) ([57b737e](https://github.com/MustardSeedNetworks/stem/commit/57b737e5ec901b1de53289f8a6ba5a2e1410658e))

## [0.32.28](https://github.com/MustardSeedNetworks/stem/compare/v0.32.27...v0.32.28) (2026-10-29)


### Bug Fixes

* **deps:** update dependency i18next to v26.5.5 ([#1951](https://github.com/MustardSeedNetworks/stem/issues/1951)) ([563db7f](https://github.com/MustardSeedNetworks/stem/commit/563db7fb7557265ea1ccf7ad27c6742a5095cc2e))
* **deps:** update dependency react-i18next to v17.1.1 ([#1952](https://github.com/MustardSeedNetworks/stem/issues/1952)) ([da1f04a](https://github.com/MustardSeedNetworks/stem/commit/da1f04a7efc6f910d45bcea427e825ef5d410235))
* **deps:** update dependency zustand to v5.0.16 ([#1950](https://github.com/MustardSeedNetworks/stem/issues/1950)) ([9009ea8](https://github.com/MustardSeedNetworks/stem/commit/9009ea8a23539a05bded6588ffa85041f18f1cb4))


### Miscellaneous

* **deps:** lock file maintenance ([#1947](https://github.com/MustardSeedNetworks/stem/issues/1947)) ([e8dc68a](https://github.com/MustardSeedNetworks/stem/commit/e8dc68a132c9290a0809718c6a0dda9c84838fa6))
* **deps:** lock file maintenance ([#1953](https://github.com/MustardSeedNetworks/stem/issues/1953)) ([1eb7103](https://github.com/MustardSeedNetworks/stem/commit/1eb7103b181cfa0f5e151c37811ab608d58ed362))

## [0.32.27](https://github.com/MustardSeedNetworks/stem/compare/v0.32.26...v0.32.27) (2026-10-28)


### Bug Fixes

* **deps:** update dependency immer to v11.2.7 ([#1945](https://github.com/MustardSeedNetworks/stem/issues/1945)) ([2f2af6d](https://github.com/MustardSeedNetworks/stem/commit/2f2af6dd7286dc62c73395cac81cf3555a0c80e6))
* **deps:** update go dependencies ([#1946](https://github.com/MustardSeedNetworks/stem/issues/1946)) ([ea7d2b0](https://github.com/MustardSeedNetworks/stem/commit/ea7d2b0ddff32861a64d7c693bf6f16911b83865))

## [0.32.26](https://github.com/MustardSeedNetworks/stem/compare/v0.32.25...v0.32.26) (2026-10-28)


### Miscellaneous

* **deps:** update dependency @biomejs/biome to v2.6.2 ([#1941](https://github.com/MustardSeedNetworks/stem/issues/1941)) ([f709db0](https://github.com/MustardSeedNetworks/stem/commit/f709db0f3edcfdf385730e615b638dc29c0b57db))
* **deps:** update github/codeql-action action to v4.39.1 ([#1944](https://github.com/MustardSeedNetworks/stem/issues/1944)) ([5554eaa](https://github.com/MustardSeedNetworks/stem/commit/5554eaab17630ad88647df8d535294938dfb8391))

## [0.32.25](https://github.com/MustardSeedNetworks/stem/compare/v0.32.24...v0.32.25) (2026-10-28)


### Bug Fixes

* **deps:** update dependency @hookform/resolvers to v6 ([#1909](https://github.com/MustardSeedNetworks/stem/issues/1909)) ([f78d019](https://github.com/MustardSeedNetworks/stem/commit/f78d0196cd033032b381500ff1d60fdc9a503d40))


### Miscellaneous

* **deps:** lock file maintenance ([#1921](https://github.com/MustardSeedNetworks/stem/issues/1921)) ([b646e3c](https://github.com/MustardSeedNetworks/stem/commit/b646e3c4242cf60aad7244ed51517679206c9a5b))

## [0.32.24](https://github.com/MustardSeedNetworks/stem/compare/v0.32.23...v0.32.24) (2026-10-28)


### Bug Fixes

* **deps:** update dependency immer to v11.2.6 ([#1937](https://github.com/MustardSeedNetworks/stem/issues/1937)) ([289b35b](https://github.com/MustardSeedNetworks/stem/commit/289b35b8d644b5e82c09a1f9ea50db714f9b56f1))

## [0.32.23](https://github.com/MustardSeedNetworks/stem/compare/v0.32.22...v0.32.23) (2026-10-28)


### Bug Fixes

* **deps:** update dependency i18next to v26.5.4 ([#1915](https://github.com/MustardSeedNetworks/stem/issues/1915)) ([bedf251](https://github.com/MustardSeedNetworks/stem/commit/bedf251e5e04d8892f8cc30175f0eccfc72e6665))
* **deps:** update dependency lucide-react to v1.61.0 ([#1939](https://github.com/MustardSeedNetworks/stem/issues/1939)) ([abf0eb6](https://github.com/MustardSeedNetworks/stem/commit/abf0eb6ffe100aa75fd672ee6ed600ea5b1807e0))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.13.9 ([#1934](https://github.com/MustardSeedNetworks/stem/issues/1934)) ([281b099](https://github.com/MustardSeedNetworks/stem/commit/281b0993a771ebfc5e20f5fb39d5ea223c231625))


### Miscellaneous

* **deps:** update dependency vite to v8.3.5 ([#1936](https://github.com/MustardSeedNetworks/stem/issues/1936)) ([d87c8bf](https://github.com/MustardSeedNetworks/stem/commit/d87c8bfc8a2754cbcf4d740f4a69e1973d37c95a))
* **deps:** update markdownlint to v0.24.0 ([#1938](https://github.com/MustardSeedNetworks/stem/issues/1938)) ([0623242](https://github.com/MustardSeedNetworks/stem/commit/0623242be9c1a16b9e0ff178c4c4e49cd647c53b))

## [0.32.22](https://github.com/MustardSeedNetworks/stem/compare/v0.32.21...v0.32.22) (2026-10-28)


### Bug Fixes

* **deps:** update dependency immer to v11.2.3 ([#1932](https://github.com/MustardSeedNetworks/stem/issues/1932)) ([e7302c2](https://github.com/MustardSeedNetworks/stem/commit/e7302c26df5c34ace8038bac3088ed577be6b1b3))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.13.8 ([#1930](https://github.com/MustardSeedNetworks/stem/issues/1930)) ([bff1344](https://github.com/MustardSeedNetworks/stem/commit/bff1344939b726afdc2ed86f0e292d2b725720f4))


### Miscellaneous

* **deps:** update dependency @chromatic-com/storybook to v5.6.0 ([#1931](https://github.com/MustardSeedNetworks/stem/issues/1931)) ([e297f08](https://github.com/MustardSeedNetworks/stem/commit/e297f0827508d2d711d7d93fe3350cc553d8990f))
* **deps:** update storybook monorepo to v10.6.3 ([#1929](https://github.com/MustardSeedNetworks/stem/issues/1929)) ([6894474](https://github.com/MustardSeedNetworks/stem/commit/6894474e8fdf82378a2b91afdf406a5b73dc0d4e))

## [0.32.21](https://github.com/MustardSeedNetworks/stem/compare/v0.32.20...v0.32.21) (2026-10-28)


### Miscellaneous

* **deps:** bump golangci-lint to v2.15.0 ([#1926](https://github.com/MustardSeedNetworks/stem/issues/1926)) ([a4c8d2b](https://github.com/MustardSeedNetworks/stem/commit/a4c8d2b09b730ec7c706482d4a6b3ef10e14fa51)), closes [#1925](https://github.com/MustardSeedNetworks/stem/issues/1925)
* **deps:** update node.js to v26.12.1 ([#1928](https://github.com/MustardSeedNetworks/stem/issues/1928)) ([7f88706](https://github.com/MustardSeedNetworks/stem/commit/7f8870675cebcb3ddac9d9bba711b1dc5673921f))

## [0.32.20](https://github.com/MustardSeedNetworks/stem/compare/v0.32.19...v0.32.20) (2026-10-27)


### Bug Fixes

* **deps:** update frontend toolchain ([#1859](https://github.com/MustardSeedNetworks/stem/issues/1859)) ([81ce6f3](https://github.com/MustardSeedNetworks/stem/commit/81ce6f3897b3ed87ecd404bceb05e10ce8235ee2))


### Continuous Integration

* drop push-time scans and reconcile releases daily ([#1828](https://github.com/MustardSeedNetworks/stem/issues/1828)) ([d537d31](https://github.com/MustardSeedNetworks/stem/commit/d537d31f30ad584d243ed0bc5920cc8c136ab224))

## [0.32.19](https://github.com/MustardSeedNetworks/stem/compare/v0.32.18...v0.32.19) (2026-10-27)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.60.0 ([#1920](https://github.com/MustardSeedNetworks/stem/issues/1920)) ([1805b55](https://github.com/MustardSeedNetworks/stem/commit/1805b55523a7c4ced6fcb773cab0bb264a4eb5bd))

## [0.32.18](https://github.com/MustardSeedNetworks/stem/compare/v0.32.17...v0.32.18) (2026-10-27)


### Bug Fixes

* **deps:** update dependency react-router to v8.5.0 ([#1916](https://github.com/MustardSeedNetworks/stem/issues/1916)) ([d669437](https://github.com/MustardSeedNetworks/stem/commit/d669437eff993b7f2325e5a2b256ca11fdbf9242))


### Miscellaneous

* **deps:** lock file maintenance ([#1917](https://github.com/MustardSeedNetworks/stem/issues/1917)) ([c617040](https://github.com/MustardSeedNetworks/stem/commit/c6170406a5f6ca20755ab94e53e4a40ec4b03903))

## [0.32.17](https://github.com/MustardSeedNetworks/stem/compare/v0.32.16...v0.32.17) (2026-10-26)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.104.5 ([#1914](https://github.com/MustardSeedNetworks/stem/issues/1914)) ([fa57b7f](https://github.com/MustardSeedNetworks/stem/commit/fa57b7ff11bc2624defa5ce048d4d7a4d1d48e7c))


### Miscellaneous

* **deps:** update dependency undici to v8.12.3 ([#1913](https://github.com/MustardSeedNetworks/stem/issues/1913)) ([6ce3937](https://github.com/MustardSeedNetworks/stem/commit/6ce3937b7fc496a24c898c387ed68e3b5dd3b0a4))

## [0.32.16](https://github.com/MustardSeedNetworks/stem/compare/v0.32.15...v0.32.16) (2026-10-26)


### Bug Fixes

* **deps:** update module github.com/mustardseednetworks/foundation to v0.13.6 ([#1910](https://github.com/MustardSeedNetworks/stem/issues/1910)) ([177a1a4](https://github.com/MustardSeedNetworks/stem/commit/177a1a4e37dbdf8b2f4df054f0cb2d1800f4071c))


### Miscellaneous

* **deps:** lock file maintenance ([#1911](https://github.com/MustardSeedNetworks/stem/issues/1911)) ([988cd58](https://github.com/MustardSeedNetworks/stem/commit/988cd58880882b90aaf69a0e1a246f7eea48cf79))

## [0.32.15](https://github.com/MustardSeedNetworks/stem/compare/v0.32.14...v0.32.15) (2026-10-25)


### Miscellaneous

* **deps:** update commitlint monorepo to v21.2.4 ([#1906](https://github.com/MustardSeedNetworks/stem/issues/1906)) ([6a5b6e9](https://github.com/MustardSeedNetworks/stem/commit/6a5b6e9ec13ca6a9f1a73b5bc447e1b5e6df0705))
* **deps:** update dependency postcss to v8.5.31 ([#1908](https://github.com/MustardSeedNetworks/stem/issues/1908)) ([2ea1725](https://github.com/MustardSeedNetworks/stem/commit/2ea1725139701d462351af32f8bfa323a637546f))

## [0.32.14](https://github.com/MustardSeedNetworks/stem/compare/v0.32.13...v0.32.14) (2026-10-25)


### Bug Fixes

* **deps:** update dependency i18next to v26.5.2 ([#1904](https://github.com/MustardSeedNetworks/stem/issues/1904)) ([351eec8](https://github.com/MustardSeedNetworks/stem/commit/351eec85d5c334218b9d4060a9ab9a93f25b9f21))

## [0.32.13](https://github.com/MustardSeedNetworks/stem/compare/v0.32.12...v0.32.13) (2026-10-24)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.104.4 ([#1901](https://github.com/MustardSeedNetworks/stem/issues/1901)) ([433be48](https://github.com/MustardSeedNetworks/stem/commit/433be4893422247006e29a7c984def4161dadc8c))
* **deps:** update dependency i18next to v26.5.0 ([#1902](https://github.com/MustardSeedNetworks/stem/issues/1902)) ([6906981](https://github.com/MustardSeedNetworks/stem/commit/6906981cc9c51b1d493071a2b8ee572a5ffa486f))
* **deps:** update dependency react-i18next to v17.1.0 ([#1903](https://github.com/MustardSeedNetworks/stem/issues/1903)) ([d346752](https://github.com/MustardSeedNetworks/stem/commit/d3467521c184578aa3d197c8c25f3dfb25e90a6d))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.13.5 ([#1899](https://github.com/MustardSeedNetworks/stem/issues/1899)) ([ee24c5b](https://github.com/MustardSeedNetworks/stem/commit/ee24c5b10d53c795e4e2ae66791b0edb660d4bb7))

## [0.32.12](https://github.com/MustardSeedNetworks/stem/compare/v0.32.11...v0.32.12) (2026-10-24)


### Bug Fixes

* **deps:** update dependency @hookform/resolvers to v5.9.2 ([#1894](https://github.com/MustardSeedNetworks/stem/issues/1894)) ([ce07e81](https://github.com/MustardSeedNetworks/stem/commit/ce07e81ada4f6a2551a89991cf74847d92361548))
* **deps:** update dependency react-i18next to v17.0.21 ([#1895](https://github.com/MustardSeedNetworks/stem/issues/1895)) ([616e9e8](https://github.com/MustardSeedNetworks/stem/commit/616e9e82f8ba7ba4730a93be63f7575552368b33))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.13.4 ([#1896](https://github.com/MustardSeedNetworks/stem/issues/1896)) ([1f3e6d7](https://github.com/MustardSeedNetworks/stem/commit/1f3e6d795304db44cc51e769ed8a3d70bb4dea1e))


### Miscellaneous

* **deps:** lock file maintenance ([#1897](https://github.com/MustardSeedNetworks/stem/issues/1897)) ([2bbbdde](https://github.com/MustardSeedNetworks/stem/commit/2bbbddefa407c023d04e4b1bf4905fe079972225))

## [0.32.11](https://github.com/MustardSeedNetworks/stem/compare/v0.32.10...v0.32.11) (2026-10-24)


### Miscellaneous

* **deps:** lock file maintenance ([#1892](https://github.com/MustardSeedNetworks/stem/issues/1892)) ([f6ba37f](https://github.com/MustardSeedNetworks/stem/commit/f6ba37f3d1cec7bb8278c2838e784360c3f3d2f9))

## [0.32.10](https://github.com/MustardSeedNetworks/stem/compare/v0.32.9...v0.32.10) (2026-10-24)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.59.0 ([#1890](https://github.com/MustardSeedNetworks/stem/issues/1890)) ([57ed75b](https://github.com/MustardSeedNetworks/stem/commit/57ed75bf5b3f4c53e435e77b76747b8b67208b57))


### Miscellaneous

* **deps:** lock file maintenance ([#1889](https://github.com/MustardSeedNetworks/stem/issues/1889)) ([39e2a35](https://github.com/MustardSeedNetworks/stem/commit/39e2a35ff49a0a3a25bcec2ed56c337215bc18b3))
* **deps:** update dependency js-yaml to v5.5.0 ([#1874](https://github.com/MustardSeedNetworks/stem/issues/1874)) ([192145c](https://github.com/MustardSeedNetworks/stem/commit/192145c91cad961fab507a9603b3d19e43db4d2b))

## [0.32.9](https://github.com/MustardSeedNetworks/stem/compare/v0.32.8...v0.32.9) (2026-10-24)


### Miscellaneous

* **deps:** lock file maintenance ([#1888](https://github.com/MustardSeedNetworks/stem/issues/1888)) ([924d8e5](https://github.com/MustardSeedNetworks/stem/commit/924d8e5f117a7fd0739d3831208ce60539a6b0d6))
* **deps:** update dependency fast-uri to v4.2.3 [security] ([#1887](https://github.com/MustardSeedNetworks/stem/issues/1887)) ([60b2c07](https://github.com/MustardSeedNetworks/stem/commit/60b2c07cc945e2a7b638c6307acfbcf92c10e06a))
* **deps:** update module github.com/golangci/golangci-lint/v2/cmd/golangci-lint to v2.15.0 ([#1883](https://github.com/MustardSeedNetworks/stem/issues/1883)) ([dafc0e7](https://github.com/MustardSeedNetworks/stem/commit/dafc0e702e1540387153751c4699438db8e2d8e8))

## [0.32.8](https://github.com/MustardSeedNetworks/stem/compare/v0.32.7...v0.32.8) (2026-10-24)


### Bug Fixes

* **deps:** update dependency react-i18next to v17.0.20 ([#1881](https://github.com/MustardSeedNetworks/stem/issues/1881)) ([073016a](https://github.com/MustardSeedNetworks/stem/commit/073016a9a866c9d34e57178d64eda5d11ca2e2f7))


### Miscellaneous

* **deps:** lock file maintenance ([#1884](https://github.com/MustardSeedNetworks/stem/issues/1884)) ([163cdc5](https://github.com/MustardSeedNetworks/stem/commit/163cdc5ddbaedc10ee82f3863a2f26858d822cdb))

## [0.32.7](https://github.com/MustardSeedNetworks/stem/compare/v0.32.6...v0.32.7) (2026-10-23)


### Bug Fixes

* **deps:** update dependency i18next to v26.4.7 ([#1876](https://github.com/MustardSeedNetworks/stem/issues/1876)) ([91b21e5](https://github.com/MustardSeedNetworks/stem/commit/91b21e5aeca47380675d44f26de90ad02bc2f0d9))
* **deps:** update dependency lucide-react to v1.58.0 ([#1878](https://github.com/MustardSeedNetworks/stem/issues/1878)) ([4c29a25](https://github.com/MustardSeedNetworks/stem/commit/4c29a254da34eb0198ced5a4a8800063ae2f8b5b))
* **deps:** update dependency react-i18next to v17.0.19 ([#1877](https://github.com/MustardSeedNetworks/stem/issues/1877)) ([76e862f](https://github.com/MustardSeedNetworks/stem/commit/76e862f36af5b94571b11b000aa8add479aaa0ec))


### Miscellaneous

* **deps:** lock file maintenance ([#1879](https://github.com/MustardSeedNetworks/stem/issues/1879)) ([61c9248](https://github.com/MustardSeedNetworks/stem/commit/61c9248251a29066acfc3745a9f819d1d21d49ec))

## [0.32.6](https://github.com/MustardSeedNetworks/stem/compare/v0.32.5...v0.32.6) (2026-10-23)


### Miscellaneous

* **deps:** lock file maintenance ([#1871](https://github.com/MustardSeedNetworks/stem/issues/1871)) ([d7b29cf](https://github.com/MustardSeedNetworks/stem/commit/d7b29cfad12baa82975f94476f2ddcaa5946cd4e))
* **deps:** lock file maintenance ([#1875](https://github.com/MustardSeedNetworks/stem/issues/1875)) ([4da0f67](https://github.com/MustardSeedNetworks/stem/commit/4da0f67121c8218345bce359cfbe7c74e0750977))
* **deps:** update mustardseednetworks/.github action to v1.14.0 ([#1870](https://github.com/MustardSeedNetworks/stem/issues/1870)) ([58d4a8f](https://github.com/MustardSeedNetworks/stem/commit/58d4a8fbdb680494eb67f86a0f9932f2661f219c))

## [0.32.5](https://github.com/MustardSeedNetworks/stem/compare/v0.32.4...v0.32.5) (2026-10-22)


### Bug Fixes

* **deps:** update dependency i18next to v26.4.6 ([#1868](https://github.com/MustardSeedNetworks/stem/issues/1868)) ([f19e969](https://github.com/MustardSeedNetworks/stem/commit/f19e9690f4e76fe7819d7fb1a69c957b645deef1))
* **deps:** update dependency react-i18next to v17.0.18 ([#1869](https://github.com/MustardSeedNetworks/stem/issues/1869)) ([03c300b](https://github.com/MustardSeedNetworks/stem/commit/03c300bc604a82ba8c728abb2aa72d78bd50266c))


### Miscellaneous

* **deps:** update dependency undici to v8.12.2 ([#1866](https://github.com/MustardSeedNetworks/stem/issues/1866)) ([6e93da8](https://github.com/MustardSeedNetworks/stem/commit/6e93da82f71e564b391580adb058c19da2b1093b))

## [0.32.4](https://github.com/MustardSeedNetworks/stem/compare/v0.32.3...v0.32.4) (2026-10-22)


### Miscellaneous

* **deps:** update dependency jsdom to v30.1.3 ([#1861](https://github.com/MustardSeedNetworks/stem/issues/1861)) ([9e040de](https://github.com/MustardSeedNetworks/stem/commit/9e040def47e7673201214544817cf0061d31cf5c))
* **deps:** update dependency undici to v8.12.1 ([#1846](https://github.com/MustardSeedNetworks/stem/issues/1846)) ([077fdd3](https://github.com/MustardSeedNetworks/stem/commit/077fdd3e99f69acbb97c9bfcf38027c2fd23764d))
* **deps:** update github/codeql-action action to v4.39.0 ([#1863](https://github.com/MustardSeedNetworks/stem/issues/1863)) ([5f508a3](https://github.com/MustardSeedNetworks/stem/commit/5f508a31e63628d4aca83d059c04e512311496bc))
* **deps:** update npm to v12.2.1 ([#1867](https://github.com/MustardSeedNetworks/stem/issues/1867)) ([565d01b](https://github.com/MustardSeedNetworks/stem/commit/565d01b4ceb21d50c362aa31a3fa8cd55355633e))

## [0.32.3](https://github.com/MustardSeedNetworks/stem/compare/v0.32.2...v0.32.3) (2026-10-22)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.104.3 ([#1862](https://github.com/MustardSeedNetworks/stem/issues/1862)) ([32748ac](https://github.com/MustardSeedNetworks/stem/commit/32748ac2f19bc58ca36d844d5a4c4f3ee117ffb5))
* **deps:** update dependency lucide-react to v1.57.0 ([#1847](https://github.com/MustardSeedNetworks/stem/issues/1847)) ([e18e9ad](https://github.com/MustardSeedNetworks/stem/commit/e18e9ad7f13fc27dbc57822e0bd8c1df57cafd12))


### Miscellaneous

* **deps:** lock file maintenance ([#1845](https://github.com/MustardSeedNetworks/stem/issues/1845)) ([6164c13](https://github.com/MustardSeedNetworks/stem/commit/6164c13b75ea8e37c0903c943b708f8d75fd3262))

## [0.32.2](https://github.com/MustardSeedNetworks/stem/compare/v0.32.1...v0.32.2) (2026-10-22)


### Bug Fixes

* **deps:** update dependency i18next to v26.4.5 ([#1858](https://github.com/MustardSeedNetworks/stem/issues/1858)) ([4b7e9ca](https://github.com/MustardSeedNetworks/stem/commit/4b7e9cab30ea0faa6741b5d63b5344c4e712c003))

## [0.32.1](https://github.com/MustardSeedNetworks/stem/compare/v0.32.0...v0.32.1) (2026-10-21)


### Code Refactoring

* **auth:** run passkey ceremonies through foundation pkg/passkey ([#1856](https://github.com/MustardSeedNetworks/stem/issues/1856)) ([52254c2](https://github.com/MustardSeedNetworks/stem/commit/52254c20b5fb57a22eeacb4df23768331929dbc0)), closes [#1855](https://github.com/MustardSeedNetworks/stem/issues/1855)

## [0.32.0](https://github.com/MustardSeedNetworks/stem/compare/v0.31.0...v0.32.0) (2026-10-21)


### Features

* **packaging:** offer automatic updates in the macOS .pkg ([#1824](https://github.com/MustardSeedNetworks/stem/issues/1824)) ([809ba6f](https://github.com/MustardSeedNetworks/stem/commit/809ba6fb08d89ec2bd8c1b8e7fbeb7014dcc3b84))


### Bug Fixes

* **ci:** don't fail release enqueue before CI Complete exists ([#1826](https://github.com/MustardSeedNetworks/stem/issues/1826)) ([3354d4c](https://github.com/MustardSeedNetworks/stem/commit/3354d4c3016152635fbbe7f556caa44e462eb394))
* **ci:** poll CI Complete with GET so the release enqueue stops 404ing ([#1849](https://github.com/MustardSeedNetworks/stem/issues/1849)) ([b15d379](https://github.com/MustardSeedNetworks/stem/commit/b15d379e053dd6fcb6982116aa43ef8a55f078c0)), closes [#1848](https://github.com/MustardSeedNetworks/stem/issues/1848)
* **deps:** build with Go 1.27.3 for GO-2026-6809 ([#1851](https://github.com/MustardSeedNetworks/stem/issues/1851)) ([d9247b8](https://github.com/MustardSeedNetworks/stem/commit/d9247b89bdd86315ee2c2dcf7f54c3365d3f67db)), closes [#1850](https://github.com/MustardSeedNetworks/stem/issues/1850)
* **deps:** update dependency @tanstack/react-query to v5.104.2 ([#1832](https://github.com/MustardSeedNetworks/stem/issues/1832)) ([98c72a2](https://github.com/MustardSeedNetworks/stem/commit/98c72a2002b39b192696ec27c0ba905ab7f3a23a))
* **deps:** update dependency i18next to v26.4.4 ([#1834](https://github.com/MustardSeedNetworks/stem/issues/1834)) ([e96f16a](https://github.com/MustardSeedNetworks/stem/commit/e96f16a659459aae577b6319e219a3237daabb02))
* **deps:** update dependency lucide-react to v1.56.0 ([#1844](https://github.com/MustardSeedNetworks/stem/issues/1844)) ([d4609da](https://github.com/MustardSeedNetworks/stem/commit/d4609da0601b7b1d040c644f5acefd6e65eb8680))
* **deps:** update dependency react-hook-form to v7.90.0 ([#1831](https://github.com/MustardSeedNetworks/stem/issues/1831)) ([f504d47](https://github.com/MustardSeedNetworks/stem/commit/f504d47921ff6d9459656ece2208ba199318e552))


### Miscellaneous

* **deps:** lock file maintenance ([#1829](https://github.com/MustardSeedNetworks/stem/issues/1829)) ([6a763a8](https://github.com/MustardSeedNetworks/stem/commit/6a763a832d4d33da167328fbeae368f3cb57f3aa))
* **deps:** lock file maintenance ([#1830](https://github.com/MustardSeedNetworks/stem/issues/1830)) ([27ed9f2](https://github.com/MustardSeedNetworks/stem/commit/27ed9f26ef31fd8dc22ab2e5c30d2ef7277afa09))
* **deps:** lock file maintenance ([#1833](https://github.com/MustardSeedNetworks/stem/issues/1833)) ([5aa1cb1](https://github.com/MustardSeedNetworks/stem/commit/5aa1cb1d95a6dffa979fbeb7f182f1fa36b37cba))
* **deps:** lock file maintenance ([#1842](https://github.com/MustardSeedNetworks/stem/issues/1842)) ([cdf3b97](https://github.com/MustardSeedNetworks/stem/commit/cdf3b97ddb1596dec9766835e86c1bdb11af78b2))
* **deps:** update actions/create-github-app-token action to v3.3.0 ([#1840](https://github.com/MustardSeedNetworks/stem/issues/1840)) ([ee2f0fa](https://github.com/MustardSeedNetworks/stem/commit/ee2f0faa2bfa58d5293194d84b593b324f0647ee))
* **deps:** update dependency @chromatic-com/storybook to v5.5.1 ([#1841](https://github.com/MustardSeedNetworks/stem/issues/1841)) ([fb79ed6](https://github.com/MustardSeedNetworks/stem/commit/fb79ed6db79e402b2cee1b4e05ce485d7946416a))
* **deps:** update dependency postcss to v8.5.30 ([#1836](https://github.com/MustardSeedNetworks/stem/issues/1836)) ([601e30b](https://github.com/MustardSeedNetworks/stem/commit/601e30b6337630d1eb3f3972489c09b0f9fe029f))
* **deps:** update frontend toolchain to v5.0.4 ([#1837](https://github.com/MustardSeedNetworks/stem/issues/1837)) ([970c026](https://github.com/MustardSeedNetworks/stem/commit/970c0264996640aca6d7c19a386c639b5321351f))
* **deps:** update module honnef.co/go/tools/cmd/staticcheck to v0.8.2 ([#1838](https://github.com/MustardSeedNetworks/stem/issues/1838)) ([880c339](https://github.com/MustardSeedNetworks/stem/commit/880c3391a3f32779c806201fe31fe3cc308729fe))
* **deps:** update node.js to v26.12.0 ([#1843](https://github.com/MustardSeedNetworks/stem/issues/1843)) ([546c478](https://github.com/MustardSeedNetworks/stem/commit/546c4785bc2d0c8da684ce23f6a93fba27c67349))
* **deps:** update ossf/scorecard-action action to v2.5.0 ([#1835](https://github.com/MustardSeedNetworks/stem/issues/1835)) ([09813c5](https://github.com/MustardSeedNetworks/stem/commit/09813c505c07ecaf11deacd7b8103faae729d9e0))
* **deps:** update storybook monorepo to v10.6.2 ([#1839](https://github.com/MustardSeedNetworks/stem/issues/1839)) ([f659667](https://github.com/MustardSeedNetworks/stem/commit/f659667554bad4d3dd69e7b792cf83847f0c517f))

## [0.31.0](https://github.com/MustardSeedNetworks/stem/compare/v0.30.2...v0.31.0) (2026-10-17)


### Features

* **packaging:** offer automatic updates when the .deb is installed ([#1821](https://github.com/MustardSeedNetworks/stem/issues/1821)) ([4a340c7](https://github.com/MustardSeedNetworks/stem/commit/4a340c780300fa94f80a2f668ba4e2160d261faa))
* **update:** add the Settings toggle for automatic updates ([#1819](https://github.com/MustardSeedNetworks/stem/issues/1819)) ([4979e1f](https://github.com/MustardSeedNetworks/stem/commit/4979e1f854354cd2c00fa4326ec74b549b90dc6f))


### Miscellaneous

* **deps:** update dependency fast-uri to v4.2.2 ([#1823](https://github.com/MustardSeedNetworks/stem/issues/1823)) ([d650e75](https://github.com/MustardSeedNetworks/stem/commit/d650e75e629fd55c64bd03ab504ea06dfff279b1))

## [0.30.2](https://github.com/MustardSeedNetworks/stem/compare/v0.30.1...v0.30.2) (2026-10-17)


### Documentation

* **audits:** record the macOS leg of the release-candidate checklist ([#1817](https://github.com/MustardSeedNetworks/stem/issues/1817)) ([6a1f66b](https://github.com/MustardSeedNetworks/stem/commit/6a1f66bd204a3401da0ad38ce90e6f4d0ce0184a)), closes [#1816](https://github.com/MustardSeedNetworks/stem/issues/1816)


### Miscellaneous

* **deps:** lock file maintenance ([#1820](https://github.com/MustardSeedNetworks/stem/issues/1820)) ([3fcfbdb](https://github.com/MustardSeedNetworks/stem/commit/3fcfbdbe2e05a20a15badcf2f3c230588646754f))

## [0.30.1](https://github.com/MustardSeedNetworks/stem/compare/v0.30.0...v0.30.1) (2026-10-17)


### Bug Fixes

* **deps:** update dependency i18next to v26.4.3 ([#1813](https://github.com/MustardSeedNetworks/stem/issues/1813)) ([d0f4152](https://github.com/MustardSeedNetworks/stem/commit/d0f4152bb766d6930102b9459f055a7bc5bbf986))
* **hooks:** run Biome from ui/ without spawning cd ([#1814](https://github.com/MustardSeedNetworks/stem/issues/1814)) ([17d66d1](https://github.com/MustardSeedNetworks/stem/commit/17d66d1ccd25c9f6a69b0c8883983bb1331c0ef0))

## [0.30.0](https://github.com/MustardSeedNetworks/stem/compare/v0.29.0...v0.30.0) (2026-10-17)


### Features

* **update:** add the daily automatic update check, off by default ([#1810](https://github.com/MustardSeedNetworks/stem/issues/1810)) ([7777be7](https://github.com/MustardSeedNetworks/stem/commit/7777be7bbe5c8bbe6dc0159a50a2132b0d74d1b9))


### Bug Fixes

* **deps:** update dependency lucide-react to v1.55.0 ([#1812](https://github.com/MustardSeedNetworks/stem/issues/1812)) ([4cc046d](https://github.com/MustardSeedNetworks/stem/commit/4cc046de9c1024d14444b2ed530a3a8e302c3b66))

## [0.29.0](https://github.com/MustardSeedNetworks/stem/compare/v0.28.0...v0.29.0) (2026-10-17)


### Features

* **update:** install a verified release in place with rollback ([#1808](https://github.com/MustardSeedNetworks/stem/issues/1808)) ([3c9fa48](https://github.com/MustardSeedNetworks/stem/commit/3c9fa48db0827b36f41ef996d239ea2828a13d37))


### Bug Fixes

* **ui:** close a modal on Escape pressed inside it ([#1807](https://github.com/MustardSeedNetworks/stem/issues/1807)) ([179130f](https://github.com/MustardSeedNetworks/stem/commit/179130fed6bc254faa10d063c0697a274d75e139)), closes [#1604](https://github.com/MustardSeedNetworks/stem/issues/1604)

## [0.28.0](https://github.com/MustardSeedNetworks/stem/compare/v0.27.14...v0.28.0) (2026-10-17)


### Features

* **update:** hold a run lock so an update never starts under a run ([#1806](https://github.com/MustardSeedNetworks/stem/issues/1806)) ([36d71cc](https://github.com/MustardSeedNetworks/stem/commit/36d71cce7ea888082f4388f3b3498a9e37150f41))


### Bug Fixes

* **security:** security fix (see advisory) ([#1803](https://github.com/MustardSeedNetworks/stem/issues/1803)) ([1cae4f9](https://github.com/MustardSeedNetworks/stem/commit/1cae4f9498ed24bc38757b4c9b1a1066aec520bf)), closes [#1802](https://github.com/MustardSeedNetworks/stem/issues/1802)

## [0.27.14](https://github.com/MustardSeedNetworks/stem/compare/v0.27.13...v0.27.14) (2026-10-17)


### Bug Fixes

* **deps:** update module golang.org/x/crypto to v0.58.0 ([#1799](https://github.com/MustardSeedNetworks/stem/issues/1799)) ([312ea91](https://github.com/MustardSeedNetworks/stem/commit/312ea91e9bc952c65af2b84da79c66c58ed3e975))


### Miscellaneous

* **deps:** lock file maintenance ([#1800](https://github.com/MustardSeedNetworks/stem/issues/1800)) ([ef7166b](https://github.com/MustardSeedNetworks/stem/commit/ef7166b40fd90cb2085bcde878e9ec092a9d24d6))
* **deps:** update dependency @types/node to v26.6.5 ([#1798](https://github.com/MustardSeedNetworks/stem/issues/1798)) ([76d6453](https://github.com/MustardSeedNetworks/stem/commit/76d6453ee3c3e04e35a69dbd467e71c9de7342d6))

## [0.27.13](https://github.com/MustardSeedNetworks/stem/compare/v0.27.12...v0.27.13) (2026-10-16)


### Documentation

* **adr:** record the in-place update design (ADR-0012) ([#1797](https://github.com/MustardSeedNetworks/stem/issues/1797)) ([a814795](https://github.com/MustardSeedNetworks/stem/commit/a814795f09fdcf46288f082fb23d2aa73f76f458))
* **audit:** record the STM-23 macOS launchd restart leg ([#1794](https://github.com/MustardSeedNetworks/stem/issues/1794)) ([a9a9fb6](https://github.com/MustardSeedNetworks/stem/commit/a9a9fb665aa261855a9fd78f5d9a0441c5ae0a35)), closes [#1648](https://github.com/MustardSeedNetworks/stem/issues/1648)

## [0.27.12](https://github.com/MustardSeedNetworks/stem/compare/v0.27.11...v0.27.12) (2026-10-16)


### Continuous Integration

* call shared product workflows for the common jobs ([#1792](https://github.com/MustardSeedNetworks/stem/issues/1792)) ([12a21a6](https://github.com/MustardSeedNetworks/stem/commit/12a21a613497623606be0a32bbb4a95029d96055))

## [0.27.11](https://github.com/MustardSeedNetworks/stem/compare/v0.27.10...v0.27.11) (2026-10-16)


### Continuous Integration

* replace the push-to-main suite with a smoke signal ([#1791](https://github.com/MustardSeedNetworks/stem/issues/1791)) ([fe08a62](https://github.com/MustardSeedNetworks/stem/commit/fe08a625b088b0379ce2e17d455e2fa524df9fae))


### Miscellaneous

* **deps:** update dependency axe-core to v4.14.0 ([#1675](https://github.com/MustardSeedNetworks/stem/issues/1675)) ([3b0fd34](https://github.com/MustardSeedNetworks/stem/commit/3b0fd34d4b6f16100c22dc1dbf3fb7cd35cdf9b1))

## [0.27.10](https://github.com/MustardSeedNetworks/stem/compare/v0.27.9...v0.27.10) (2026-10-16)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.54.0 ([#1789](https://github.com/MustardSeedNetworks/stem/issues/1789)) ([7d59bdd](https://github.com/MustardSeedNetworks/stem/commit/7d59bddfcbc35d3f523365da61d98d9a92ab1e2d))


### Miscellaneous

* **deps:** lock file maintenance ([#1787](https://github.com/MustardSeedNetworks/stem/issues/1787)) ([1c451ff](https://github.com/MustardSeedNetworks/stem/commit/1c451ff6893a71e486bfb4dedc862d48bb6a2800))

## [0.27.9](https://github.com/MustardSeedNetworks/stem/compare/v0.27.8...v0.27.9) (2026-10-16)


### Continuous Integration

* **workflows:** stop PRs the merge queue keeps ejecting ([#1784](https://github.com/MustardSeedNetworks/stem/issues/1784)) ([db486f4](https://github.com/MustardSeedNetworks/stem/commit/db486f4ecd08dffd4626f2adba9e15a9f963dcde)), closes [#1783](https://github.com/MustardSeedNetworks/stem/issues/1783)


### Miscellaneous

* **deps:** lock file maintenance ([#1785](https://github.com/MustardSeedNetworks/stem/issues/1785)) ([c4d3842](https://github.com/MustardSeedNetworks/stem/commit/c4d3842864b263232edf3bcb30ee936cbe205f6d))

## [0.27.8](https://github.com/MustardSeedNetworks/stem/compare/v0.27.7...v0.27.8) (2026-10-16)


### Bug Fixes

* **ci:** enqueue the release PR at the front of the merge queue ([#1776](https://github.com/MustardSeedNetworks/stem/issues/1776)) ([befa7c9](https://github.com/MustardSeedNetworks/stem/commit/befa7c9f5818ddcf9d9864e41ada5a452f311b8c))


### Continuous Integration

* **license:** scan PRs only when a dependency manifest changes ([#1782](https://github.com/MustardSeedNetworks/stem/issues/1782)) ([ffe1212](https://github.com/MustardSeedNetworks/stem/commit/ffe1212b19b82422ce32dda0527013d4dddc74eb)), closes [#1781](https://github.com/MustardSeedNetworks/stem/issues/1781)
* **workflows:** fold the three PR-hygiene workflows into one ([#1779](https://github.com/MustardSeedNetworks/stem/issues/1779)) ([c339dea](https://github.com/MustardSeedNetworks/stem/commit/c339dea2aba6ae59d86cf65d2d7e862367ec58e1)), closes [#1778](https://github.com/MustardSeedNetworks/stem/issues/1778)

## [0.27.7](https://github.com/MustardSeedNetworks/stem/compare/v0.27.6...v0.27.7) (2026-10-15)


### Bug Fixes

* **dataplane:** pass the test master host's own traffic to the stack under AF_XDP ([#1773](https://github.com/MustardSeedNetworks/stem/issues/1773)) ([bf13829](https://github.com/MustardSeedNetworks/stem/commit/bf1382972a23bbe66b2d9b2e492965f467cff755)), closes [#1767](https://github.com/MustardSeedNetworks/stem/issues/1767)
* **license:** adopt the foundation v0.9.0 device fingerprint ([#1774](https://github.com/MustardSeedNetworks/stem/issues/1774)) ([127b8e1](https://github.com/MustardSeedNetworks/stem/commit/127b8e1fbacb0a931a4d9086a0d0592de1c11efb))
* **reflector:** pass the host's own traffic to the stack under AF_XDP ([#1768](https://github.com/MustardSeedNetworks/stem/issues/1768)) ([3a5bd25](https://github.com/MustardSeedNetworks/stem/commit/3a5bd25266d9b75a898b2ac14030d54bdb56a55b))


### Continuous Integration

* **conformance:** pin ci-conformance to .github v1.14.0 ([#1772](https://github.com/MustardSeedNetworks/stem/issues/1772)) ([80fa716](https://github.com/MustardSeedNetworks/stem/commit/80fa716181361fdfca3d051d535f51e27c6aaa04)), closes [#1771](https://github.com/MustardSeedNetworks/stem/issues/1771)


### Miscellaneous

* **deps:** lock file maintenance ([#1769](https://github.com/MustardSeedNetworks/stem/issues/1769)) ([6907fef](https://github.com/MustardSeedNetworks/stem/commit/6907fef122f01fbbe3868e38c53106004da996a9))

## [0.27.6](https://github.com/MustardSeedNetworks/stem/compare/v0.27.5...v0.27.6) (2026-10-15)


### Bug Fixes

* **dataplane:** load our own XSK program so AF_XDP runs without CAP_SYS_ADMIN ([#1762](https://github.com/MustardSeedNetworks/stem/issues/1762)) ([0572067](https://github.com/MustardSeedNetworks/stem/commit/05720672eca65487dcb6101881476ff331b39e25))
* **help:** name only the flags stem test defines in Parameters tables ([#1760](https://github.com/MustardSeedNetworks/stem/issues/1760)) ([8826891](https://github.com/MustardSeedNetworks/stem/commit/8826891d32cbedc1094cd66776531dcfb639d656)), closes [#1581](https://github.com/MustardSeedNetworks/stem/issues/1581)
* **reflector:** report the frames the kernel drops before the reflector reads them ([#1766](https://github.com/MustardSeedNetworks/stem/issues/1766)) ([b5b71df](https://github.com/MustardSeedNetworks/stem/commit/b5b71df2cdae5b2ce8f54c75df923ecf4ca6ab6e)), closes [#1725](https://github.com/MustardSeedNetworks/stem/issues/1725)
* **reflector:** stop double-booking AF_XDP frames and stranding the TX tail ([#1726](https://github.com/MustardSeedNetworks/stem/issues/1726)) ([4f5b1eb](https://github.com/MustardSeedNetworks/stem/commit/4f5b1eb838ad26e4ee4ffe9dfcc295a95844a1e8))


### Miscellaneous

* **deps:** lock file maintenance ([#1764](https://github.com/MustardSeedNetworks/stem/issues/1764)) ([7775989](https://github.com/MustardSeedNetworks/stem/commit/7775989ac2e6be404a1020c230b77f169d62e2e8))
* **deps:** update dependency vite to v8.3.4 ([#1737](https://github.com/MustardSeedNetworks/stem/issues/1737)) ([0b008c5](https://github.com/MustardSeedNetworks/stem/commit/0b008c5d0335c1a1042f78eb4599947ba5e6985b))
* **deps:** update github/codeql-action action to v4.38.3 ([#1763](https://github.com/MustardSeedNetworks/stem/issues/1763)) ([a9cb2b9](https://github.com/MustardSeedNetworks/stem/commit/a9cb2b92445a807452a10c0de3abbb120856acb4))

## [0.27.5](https://github.com/MustardSeedNetworks/stem/compare/v0.27.4...v0.27.5) (2026-10-15)


### Bug Fixes

* **help:** key help topics by the test types stem test accepts ([#1756](https://github.com/MustardSeedNetworks/stem/issues/1756)) ([641d54d](https://github.com/MustardSeedNetworks/stem/commit/641d54da97190305d1b0ea738b138d656057ca87)), closes [#1745](https://github.com/MustardSeedNetworks/stem/issues/1745)


### Miscellaneous

* **deps:** lock file maintenance ([#1757](https://github.com/MustardSeedNetworks/stem/issues/1757)) ([e31b22a](https://github.com/MustardSeedNetworks/stem/commit/e31b22aaccd6326458d23f5286e41bdccdab1a4d))

## [0.27.4](https://github.com/MustardSeedNetworks/stem/compare/v0.27.3...v0.27.4) (2026-10-15)


### Bug Fixes

* **dataplane:** name the AF_XDP capability failure instead of stranding a program ([#1750](https://github.com/MustardSeedNetworks/stem/issues/1750)) ([a5355d8](https://github.com/MustardSeedNetworks/stem/commit/a5355d845ad991551b371de7bf18d837fd488ca3))
* **deps:** update dependency lucide-react to v1.53.0 ([#1752](https://github.com/MustardSeedNetworks/stem/issues/1752)) ([5f02602](https://github.com/MustardSeedNetworks/stem/commit/5f0260285fb5a469f539828ed2738c8b6b123f1c))
* **trafficgen:** refuse the burst, VLAN and MAC settings the generator never applies ([#1754](https://github.com/MustardSeedNetworks/stem/issues/1754)) ([adc7947](https://github.com/MustardSeedNetworks/stem/commit/adc794735d1aa6101c743765b691aeae0eba484e)), closes [#1744](https://github.com/MustardSeedNetworks/stem/issues/1744)
* **y1564:** refuse the VLAN, PCP and colour-aware settings the generator never applies ([#1755](https://github.com/MustardSeedNetworks/stem/issues/1755)) ([15ecd77](https://github.com/MustardSeedNetworks/stem/commit/15ecd77728ff97ab1ffb529ad37f42a1cf1524d1)), closes [#1753](https://github.com/MustardSeedNetworks/stem/issues/1753)

## [0.27.3](https://github.com/MustardSeedNetworks/stem/compare/v0.27.2...v0.27.3) (2026-10-15)


### Bug Fixes

* **ui:** send the test ids the daemon runs, so MEF Full Test starts ([#1746](https://github.com/MustardSeedNetworks/stem/issues/1746)) ([af05ca4](https://github.com/MustardSeedNetworks/stem/commit/af05ca4282f5cc91bd317210dc8d659732d0b042)), closes [#1708](https://github.com/MustardSeedNetworks/stem/issues/1708)
* **y1564:** report FD and FDV as not measured when no frame comes back ([#1742](https://github.com/MustardSeedNetworks/stem/issues/1742)) ([e633d83](https://github.com/MustardSeedNetworks/stem/commit/e633d83a7d01f4712e62e14ea2f6cf12e90aa455)), closes [#1732](https://github.com/MustardSeedNetworks/stem/issues/1732)
* **y1731:** fail a test that gets no frame back ([#1738](https://github.com/MustardSeedNetworks/stem/issues/1738)) ([0f67927](https://github.com/MustardSeedNetworks/stem/commit/0f6792707bbf8f249a875b8a9c283fdfac9f02dd)), closes [#1731](https://github.com/MustardSeedNetworks/stem/issues/1731)
* **y1731:** send the configured count at the configured interval ([#1743](https://github.com/MustardSeedNetworks/stem/issues/1743)) ([56ad893](https://github.com/MustardSeedNetworks/stem/commit/56ad89381293790960e60870ae0866ca9f130d50)), closes [#1736](https://github.com/MustardSeedNetworks/stem/issues/1736)


### Documentation

* **audits:** record the v0.27.2 release-candidate run on Ubuntu and Fedora ([#1748](https://github.com/MustardSeedNetworks/stem/issues/1748)) ([1dbb265](https://github.com/MustardSeedNetworks/stem/commit/1dbb2655700b2aeaeda3b4795741d2e72e2606ae))


### Continuous Integration

* **e2e:** bump Playwright to 1.64.0 and run WebKit in its image again ([#1740](https://github.com/MustardSeedNetworks/stem/issues/1740)) ([b9973e8](https://github.com/MustardSeedNetworks/stem/commit/b9973e886f0e4c70c6d67d00ee78d57dc4dabd95)), closes [#1528](https://github.com/MustardSeedNetworks/stem/issues/1528)


### Miscellaneous

* **deps:** lock file maintenance ([#1741](https://github.com/MustardSeedNetworks/stem/issues/1741)) ([2ebcc52](https://github.com/MustardSeedNetworks/stem/commit/2ebcc527015006b70f3dcaa8b22df38aa266b1c7))
* **deps:** update actions/setup-node action to v7.1.0 ([#1749](https://github.com/MustardSeedNetworks/stem/issues/1749)) ([bce4ce2](https://github.com/MustardSeedNetworks/stem/commit/bce4ce2f3bbbbbb2999a7c623921368389ddd1ce))

## [0.27.2](https://github.com/MustardSeedNetworks/stem/compare/v0.27.1...v0.27.2) (2026-10-14)


### Miscellaneous

* **deps:** lock file maintenance ([#1734](https://github.com/MustardSeedNetworks/stem/issues/1734)) ([c6412dd](https://github.com/MustardSeedNetworks/stem/commit/c6412dd260ac4cf020f157e714a1280c8fc0d99d))

## [0.27.1](https://github.com/MustardSeedNetworks/stem/compare/v0.27.0...v0.27.1) (2026-10-14)


### Documentation

* **audit:** add the Link-Live result IDs to the STM-11 comparison ([#1727](https://github.com/MustardSeedNetworks/stem/issues/1727)) ([eae68ac](https://github.com/MustardSeedNetworks/stem/commit/eae68acc418cd329eed4cba1c4c22e18037391cb))
* **audits:** record stem measured through a niac reflector (STM-12) ([#1733](https://github.com/MustardSeedNetworks/stem/issues/1733)) ([ff2e554](https://github.com/MustardSeedNetworks/stem/commit/ff2e554f30b882cf14b87380a584dbe4d113599f))


### Miscellaneous

* **deps:** lock file maintenance ([#1729](https://github.com/MustardSeedNetworks/stem/issues/1729)) ([4eace40](https://github.com/MustardSeedNetworks/stem/commit/4eace40fdc8198220498ea268a5b8b6923eaa754))
* **deps:** update pre-commit hook pre-commit/mirrors-clang-format to v23.1.3 ([#1728](https://github.com/MustardSeedNetworks/stem/issues/1728)) ([079afea](https://github.com/MustardSeedNetworks/stem/commit/079afea3c716611698a66018bccdd1e37813b493))

## [0.27.0](https://github.com/MustardSeedNetworks/stem/compare/v0.26.26...v0.27.0) (2026-10-14)


### Features

* **y1564:** report test-host stalls that can pass for path delay ([#1724](https://github.com/MustardSeedNetworks/stem/issues/1724)) ([8239a65](https://github.com/MustardSeedNetworks/stem/commit/8239a650d15d45690b7e1971e23b0e1d4d367651)), closes [#1717](https://github.com/MustardSeedNetworks/stem/issues/1717)


### Bug Fixes

* **dataplane:** time replies as they arrive, not when a timer next fires ([#1718](https://github.com/MustardSeedNetworks/stem/issues/1718)) ([e36f678](https://github.com/MustardSeedNetworks/stem/commit/e36f678e4f0ee8fb8a2e44049902fbbe48a1e4b8)), closes [#1681](https://github.com/MustardSeedNetworks/stem/issues/1681)
* **mef:** configure MEF runs from the Y.1564 service block ([#1709](https://github.com/MustardSeedNetworks/stem/issues/1709)) ([f47e2e6](https://github.com/MustardSeedNetworks/stem/commit/f47e2e6b55f2cc03f2f75f43e1660f431e7cdad4)), closes [#1556](https://github.com/MustardSeedNetworks/stem/issues/1556)
* **reflector:** delete the AF_XDP eBPF filter loader that never ran ([#1721](https://github.com/MustardSeedNetworks/stem/issues/1721)) ([7565c27](https://github.com/MustardSeedNetworks/stem/commit/7565c271d1bdc092fadc7fb246c98aa135a606cf)), closes [#1569](https://github.com/MustardSeedNetworks/stem/issues/1569)
* **test:** give the AF_XDP test veth pair fixed MACs ([#1712](https://github.com/MustardSeedNetworks/stem/issues/1712)) ([4c1c0c4](https://github.com/MustardSeedNetworks/stem/commit/4c1c0c48779fb90f1af4fb67a7093dd8aaacbcdb)), closes [#1692](https://github.com/MustardSeedNetworks/stem/issues/1692)


### Continuous Integration

* **release:** judge pending release notes on merge_group only ([#1713](https://github.com/MustardSeedNetworks/stem/issues/1713)) ([e2ae1f6](https://github.com/MustardSeedNetworks/stem/commit/e2ae1f675e6f5f54079cbe8e0bf779c69ac7185b)), closes [#1582](https://github.com/MustardSeedNetworks/stem/issues/1582)


### Miscellaneous

* **dataplane:** delete platform_stub.h, which nothing includes ([#1722](https://github.com/MustardSeedNetworks/stem/issues/1722)) ([07d1520](https://github.com/MustardSeedNetworks/stem/commit/07d152014a73017a08ebfc43a370225a570d7af0)), closes [#1593](https://github.com/MustardSeedNetworks/stem/issues/1593)
* **deps:** lock file maintenance ([#1714](https://github.com/MustardSeedNetworks/stem/issues/1714)) ([fd7b499](https://github.com/MustardSeedNetworks/stem/commit/fd7b49904622898fa17651be1ad7dc50640059e1))
* **deps:** lock file maintenance ([#1715](https://github.com/MustardSeedNetworks/stem/issues/1715)) ([aeb579a](https://github.com/MustardSeedNetworks/stem/commit/aeb579a07e02f16b766a25344e3e8f39ac795c60))
* **deps:** lock file maintenance ([#1716](https://github.com/MustardSeedNetworks/stem/issues/1716)) ([410a86a](https://github.com/MustardSeedNetworks/stem/commit/410a86ad3f63550cd1d021b13ac4d379ea127027))
* **deps:** lock file maintenance ([#1723](https://github.com/MustardSeedNetworks/stem/issues/1723)) ([073c8ff](https://github.com/MustardSeedNetworks/stem/commit/073c8ff253bba7708925e4d23e3e48c480c6e14f))
* **deps:** update dependency @babel/core to v8.0.7 ([#1719](https://github.com/MustardSeedNetworks/stem/issues/1719)) ([f596876](https://github.com/MustardSeedNetworks/stem/commit/f5968768a2e2dd74eea21dcbe069a0b168a0c844))
* **deps:** update github actions ([#1720](https://github.com/MustardSeedNetworks/stem/issues/1720)) ([963c898](https://github.com/MustardSeedNetworks/stem/commit/963c89829bf941c94c5d32864af7a80083f85db1))

## [0.26.26](https://github.com/MustardSeedNetworks/stem/compare/v0.26.25...v0.26.26) (2026-10-14)


### Bug Fixes

* **ci:** skip the reflect bench gate when the benchmark binaries are identical ([#1705](https://github.com/MustardSeedNetworks/stem/issues/1705)) ([cb14814](https://github.com/MustardSeedNetworks/stem/commit/cb1481418046ab7f1ed653956c9f790922e25f9e)), closes [#1697](https://github.com/MustardSeedNetworks/stem/issues/1697)


### Miscellaneous

* **deps:** lock file maintenance ([#1706](https://github.com/MustardSeedNetworks/stem/issues/1706)) ([5c1931a](https://github.com/MustardSeedNetworks/stem/commit/5c1931a928216e964c50872c6740dbe8d78cf2cf))

## [0.26.25](https://github.com/MustardSeedNetworks/stem/compare/v0.26.24...v0.26.25) (2026-10-14)


### Bug Fixes

* **ci:** let the release-notes guard pass commits merged after an untagged release ([#1704](https://github.com/MustardSeedNetworks/stem/issues/1704)) ([6dc699d](https://github.com/MustardSeedNetworks/stem/commit/6dc699d02cffd83e2716175f2b60603978791c84)), closes [#1702](https://github.com/MustardSeedNetworks/stem/issues/1702)
* **y1564:** take FDV as the 99.9th-percentile delay minus the minimum ([#1701](https://github.com/MustardSeedNetworks/stem/issues/1701)) ([4fd80e6](https://github.com/MustardSeedNetworks/stem/commit/4fd80e60f81352b09df081eb87e02b14e03e1846))
* **y1731:** send the configured frame size on every trial ([#1694](https://github.com/MustardSeedNetworks/stem/issues/1694)) ([99f2146](https://github.com/MustardSeedNetworks/stem/commit/99f2146c717dec6c56a6ea7cc86d9ec300957d7d)), closes [#1555](https://github.com/MustardSeedNetworks/stem/issues/1555)

## [0.26.24](https://github.com/MustardSeedNetworks/stem/compare/v0.26.23...v0.26.24) (2026-10-14)


### Bug Fixes

* **rfc2544:** time latency at the measured throughput, not at line rate ([#1699](https://github.com/MustardSeedNetworks/stem/issues/1699)) ([eed1189](https://github.com/MustardSeedNetworks/stem/commit/eed11894ca0eb55ee65d2ac1187708e6317af33d)), closes [#1680](https://github.com/MustardSeedNetworks/stem/issues/1680)


### Miscellaneous

* **deps:** lock file maintenance ([#1698](https://github.com/MustardSeedNetworks/stem/issues/1698)) ([41272f6](https://github.com/MustardSeedNetworks/stem/commit/41272f6c846e7a47bf66e5e03c37ae166195a2ff))

## [0.26.23](https://github.com/MustardSeedNetworks/stem/compare/v0.26.22...v0.26.23) (2026-10-14)


### Bug Fixes

* **trafficgen:** fail a custom stream that gets no frames back ([#1693](https://github.com/MustardSeedNetworks/stem/issues/1693)) ([fd27077](https://github.com/MustardSeedNetworks/stem/commit/fd27077fbff4419c4f4778e046cee8bc2fad733c)), closes [#1563](https://github.com/MustardSeedNetworks/stem/issues/1563)


### Miscellaneous

* **deps:** update node.js to v26.11.1 ([#1695](https://github.com/MustardSeedNetworks/stem/issues/1695)) ([236a7b5](https://github.com/MustardSeedNetworks/stem/commit/236a7b5813ddecbc57089ecb7332d1588310f84a))

## [0.26.22](https://github.com/MustardSeedNetworks/stem/compare/v0.26.21...v0.26.22) (2026-10-13)


### Bug Fixes

* **cli:** render run-plan step measurements and keep --json/--csv stdout clean ([#1686](https://github.com/MustardSeedNetworks/stem/issues/1686)) ([6c2b588](https://github.com/MustardSeedNetworks/stem/commit/6c2b588ca81f85ba1e7450a4c46dd4ac78ec49e4)), closes [#1682](https://github.com/MustardSeedNetworks/stem/issues/1682)
* **deps:** update dependency react-i18next to v17.0.16 ([#1685](https://github.com/MustardSeedNetworks/stem/issues/1685)) ([ce8e239](https://github.com/MustardSeedNetworks/stem/commit/ce8e239bf0c448dae1dee8f13d48b793920ceba6))
* **deps:** update module golang.org/x/sys to v0.49.0 ([#1687](https://github.com/MustardSeedNetworks/stem/issues/1687)) ([1e22351](https://github.com/MustardSeedNetworks/stem/commit/1e22351beb6cf5d86cc4917d538340973f4b4281))
* **rfc2544:** count only responses to frames sent inside the measured window ([#1690](https://github.com/MustardSeedNetworks/stem/issues/1690)) ([248363d](https://github.com/MustardSeedNetworks/stem/commit/248363d806bf5b0e2accc3db263b9996aa60b3d0)), closes [#1551](https://github.com/MustardSeedNetworks/stem/issues/1551)


### Miscellaneous

* **deps:** lock file maintenance ([#1688](https://github.com/MustardSeedNetworks/stem/issues/1688)) ([711bbfd](https://github.com/MustardSeedNetworks/stem/commit/711bbfd9310dcb0ebce36f7a055cbdbf22020691))
* **deps:** lock file maintenance ([#1691](https://github.com/MustardSeedNetworks/stem/issues/1691)) ([2713645](https://github.com/MustardSeedNetworks/stem/commit/2713645382a71448e302a14c15e0245803192fef))

## [0.26.21](https://github.com/MustardSeedNetworks/stem/compare/v0.26.20...v0.26.21) (2026-10-13)


### Documentation

* **audit:** record the stem vs EtherScope routed comparison (STM-11) ([#1684](https://github.com/MustardSeedNetworks/stem/issues/1684)) ([a1167ec](https://github.com/MustardSeedNetworks/stem/commit/a1167ec8f808b4e01df78a9f2b68eb327ba0868e))


### Miscellaneous

* **deps:** update dependency vite to v8.3.3 ([#1678](https://github.com/MustardSeedNetworks/stem/issues/1678)) ([142ae3f](https://github.com/MustardSeedNetworks/stem/commit/142ae3fe4995c9ae2a42cdb98ab862817091ab70))

## [0.26.20](https://github.com/MustardSeedNetworks/stem/compare/v0.26.19...v0.26.20) (2026-10-13)


### Miscellaneous

* **deps:** lock file maintenance ([#1676](https://github.com/MustardSeedNetworks/stem/issues/1676)) ([0b489c4](https://github.com/MustardSeedNetworks/stem/commit/0b489c44461e0ec6ef833e7c31fcb7aecbdd674b))
* **deps:** update dependency js-yaml to v5.4.3 ([#1673](https://github.com/MustardSeedNetworks/stem/issues/1673)) ([2d889bc](https://github.com/MustardSeedNetworks/stem/commit/2d889bcdaafd69738194d05cc51cf1f5de5150a3))
* **deps:** update dependency nanoid to v6.0.2 ([#1674](https://github.com/MustardSeedNetworks/stem/issues/1674)) ([8b9ebe4](https://github.com/MustardSeedNetworks/stem/commit/8b9ebe403829bded5896aeb95e0a3478889e7416))

## [0.26.19](https://github.com/MustardSeedNetworks/stem/compare/v0.26.18...v0.26.19) (2026-10-12)


### Miscellaneous

* **deps:** lock file maintenance ([#1667](https://github.com/MustardSeedNetworks/stem/issues/1667)) ([3e385cc](https://github.com/MustardSeedNetworks/stem/commit/3e385cc83dd46f5a981b5f756a8e9b2e7a0152cf))
* **deps:** lock file maintenance ([#1671](https://github.com/MustardSeedNetworks/stem/issues/1671)) ([b6c38af](https://github.com/MustardSeedNetworks/stem/commit/b6c38af04e388af8b54b15e2744885b14b2348dd))
* **deps:** lock file maintenance ([#1672](https://github.com/MustardSeedNetworks/stem/issues/1672)) ([9361c37](https://github.com/MustardSeedNetworks/stem/commit/9361c3793a2dcdb233719c4e0a74292edb8e5a54))
* **deps:** update dependency @vitejs/plugin-react to v6.1.2 ([#1669](https://github.com/MustardSeedNetworks/stem/issues/1669)) ([3aaae56](https://github.com/MustardSeedNetworks/stem/commit/3aaae5670647dc89f8bd752a85086c81c1ce8a90))
* **deps:** update dependency postcss to v8.5.29 ([#1670](https://github.com/MustardSeedNetworks/stem/issues/1670)) ([64bc6d7](https://github.com/MustardSeedNetworks/stem/commit/64bc6d73ae85779d63b458c16164552ba84301c7))

## [0.26.18](https://github.com/MustardSeedNetworks/stem/compare/v0.26.17...v0.26.18) (2026-10-11)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.52.0 ([#1663](https://github.com/MustardSeedNetworks/stem/issues/1663)) ([ec38086](https://github.com/MustardSeedNetworks/stem/commit/ec380860de9808920027933e89dcc663872aeafe))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.7.4 ([#1662](https://github.com/MustardSeedNetworks/stem/issues/1662)) ([05ff804](https://github.com/MustardSeedNetworks/stem/commit/05ff8048efc814e5d3fac5ca1ff47e50ad767d62))


### Miscellaneous

* **deps:** lock file maintenance ([#1664](https://github.com/MustardSeedNetworks/stem/issues/1664)) ([040674d](https://github.com/MustardSeedNetworks/stem/commit/040674dcdef0a64b0314a154ebabced99c6f82d2))
* **deps:** update dependency jsdom to v30.1.2 ([#1665](https://github.com/MustardSeedNetworks/stem/issues/1665)) ([a29a501](https://github.com/MustardSeedNetworks/stem/commit/a29a501de74c19e50652e858491bf6f30763da80))

## [0.26.17](https://github.com/MustardSeedNetworks/stem/compare/v0.26.16...v0.26.17) (2026-10-11)


### Bug Fixes

* **cli:** name the launchd start command in the macOS no-daemon hint ([#1661](https://github.com/MustardSeedNetworks/stem/issues/1661)) ([f08cb3a](https://github.com/MustardSeedNetworks/stem/commit/f08cb3af1e6197c6103dd64a5d73a9a606d26e4b)), closes [#1658](https://github.com/MustardSeedNetworks/stem/issues/1658)
* **cli:** report a 403 as a refused request, not a rejected credential ([#1659](https://github.com/MustardSeedNetworks/stem/issues/1659)) ([a005b22](https://github.com/MustardSeedNetworks/stem/commit/a005b22dd3dd4db65c05d8452a6e2d1049eb03fd))

## [0.26.16](https://github.com/MustardSeedNetworks/stem/compare/v0.26.15...v0.26.16) (2026-10-11)


### Bug Fixes

* **api:** refuse reflector and test starts on a build without a dataplane ([#1654](https://github.com/MustardSeedNetworks/stem/issues/1654)) ([2bd0d97](https://github.com/MustardSeedNetworks/stem/commit/2bd0d971cfd94339b9ef945f25fc3b94649c56f7))


### Miscellaneous

* **deps:** update ubuntu:26.04 docker digest to f144425 ([#1656](https://github.com/MustardSeedNetworks/stem/issues/1656)) ([4876019](https://github.com/MustardSeedNetworks/stem/commit/4876019ba249e1fa6d845852767eb476b83310a5))

## [0.26.15](https://github.com/MustardSeedNetworks/stem/compare/v0.26.14...v0.26.15) (2026-10-10)


### Bug Fixes

* **cli:** look for a macOS daemon in /usr/local/stem ([#1653](https://github.com/MustardSeedNetworks/stem/issues/1653)) ([feb0357](https://github.com/MustardSeedNetworks/stem/commit/feb035784fc576b48a83c5b8808a4f8beeead51f)), closes [#1649](https://github.com/MustardSeedNetworks/stem/issues/1649)


### Documentation

* **audit:** record the STM-23 macOS tarball upgrade leg ([#1651](https://github.com/MustardSeedNetworks/stem/issues/1651)) ([c935a7f](https://github.com/MustardSeedNetworks/stem/commit/c935a7f5317f472fa161153395a20c2ed5dde778))

## [0.26.14](https://github.com/MustardSeedNetworks/stem/compare/v0.26.13...v0.26.14) (2026-10-10)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.51.0 ([#1646](https://github.com/MustardSeedNetworks/stem/issues/1646)) ([496465f](https://github.com/MustardSeedNetworks/stem/commit/496465f506aff1045a08fd918e711662184cbe13))


### Miscellaneous

* **deps:** lock file maintenance ([#1645](https://github.com/MustardSeedNetworks/stem/issues/1645)) ([e5ed5ba](https://github.com/MustardSeedNetworks/stem/commit/e5ed5bafb9a43e6e9d5355acf29cf5e4a86f7af5))

## [0.26.13](https://github.com/MustardSeedNetworks/stem/compare/v0.26.12...v0.26.13) (2026-10-10)


### Bug Fixes

* **deps:** move to Go 1.27.2 for the net/http HTTP/2 CVEs ([#1643](https://github.com/MustardSeedNetworks/stem/issues/1643)) ([09bfdd4](https://github.com/MustardSeedNetworks/stem/commit/09bfdd4cde5b8ab8ce014090a138d91f8770934a)), closes [#1642](https://github.com/MustardSeedNetworks/stem/issues/1642)
* **deps:** update dependency @tanstack/react-query to v5.104.1 ([#1638](https://github.com/MustardSeedNetworks/stem/issues/1638)) ([13000bc](https://github.com/MustardSeedNetworks/stem/commit/13000bc1750f7f4665d79d9f93e38f81f27b463e))
* **deps:** update dependency immer to v11.1.21 ([#1641](https://github.com/MustardSeedNetworks/stem/issues/1641)) ([71b7a7a](https://github.com/MustardSeedNetworks/stem/commit/71b7a7a6fd4a7c2a87d960f531954a762fbebb59))
* **deps:** update dependency lucide-react to v1.50.0 ([#1640](https://github.com/MustardSeedNetworks/stem/issues/1640)) ([8c503fb](https://github.com/MustardSeedNetworks/stem/commit/8c503fb7bb5eae00bf7dd85b2012fe8afbadb7f5))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.7.2 ([#1639](https://github.com/MustardSeedNetworks/stem/issues/1639)) ([7ee3366](https://github.com/MustardSeedNetworks/stem/commit/7ee3366439fe6f1448a142076321782944f20e27))


### Miscellaneous

* **deps:** lock file maintenance ([#1637](https://github.com/MustardSeedNetworks/stem/issues/1637)) ([af89242](https://github.com/MustardSeedNetworks/stem/commit/af89242fdadce30f5ea173f49a7079f9366e641f))
* **deps:** update dependency @types/node to v26.6.4 ([#1636](https://github.com/MustardSeedNetworks/stem/issues/1636)) ([13ae27a](https://github.com/MustardSeedNetworks/stem/commit/13ae27a973b4c0aba9db058180dff32eb9ecc99e))

## [0.26.12](https://github.com/MustardSeedNetworks/stem/compare/v0.26.11...v0.26.12) (2026-10-08)


### Bug Fixes

* **theme:** paint native controls in the active theme's color scheme ([#1632](https://github.com/MustardSeedNetworks/stem/issues/1632)) ([cb312b0](https://github.com/MustardSeedNetworks/stem/commit/cb312b0a1444e2f90e0617c477e96a912f677dbf)), closes [#1631](https://github.com/MustardSeedNetworks/stem/issues/1631)


### Miscellaneous

* **deps:** lock file maintenance ([#1635](https://github.com/MustardSeedNetworks/stem/issues/1635)) ([34289ee](https://github.com/MustardSeedNetworks/stem/commit/34289ee7621c127693a7fb99ea4db7822a94c1ad))
* **deps:** update pre-commit hook pre-commit/mirrors-clang-format to v23.1.2 ([#1634](https://github.com/MustardSeedNetworks/stem/issues/1634)) ([399a0cc](https://github.com/MustardSeedNetworks/stem/commit/399a0cc002260aadf67754bd58b73febee96884c))

## [0.26.11](https://github.com/MustardSeedNetworks/stem/compare/v0.26.10...v0.26.11) (2026-10-08)


### Miscellaneous

* **deps:** lock file maintenance ([#1629](https://github.com/MustardSeedNetworks/stem/issues/1629)) ([6ba5d86](https://github.com/MustardSeedNetworks/stem/commit/6ba5d861d21c7c703bf11f7b9e9b16d98235e204))
* **deps:** update dependency @chromatic-com/storybook to v5.4.0 ([#1628](https://github.com/MustardSeedNetworks/stem/issues/1628)) ([9e229b7](https://github.com/MustardSeedNetworks/stem/commit/9e229b7fde470e13abd9f5e5cab95e605fe8c4b0))
* **deps:** update dependency vite to v8.3.2 ([#1627](https://github.com/MustardSeedNetworks/stem/issues/1627)) ([a544f7f](https://github.com/MustardSeedNetworks/stem/commit/a544f7f1e0873b3c1799741f95301219fe50e86f))

## [0.26.10](https://github.com/MustardSeedNetworks/stem/compare/v0.26.9...v0.26.10) (2026-10-07)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.49.0 ([#1621](https://github.com/MustardSeedNetworks/stem/issues/1621)) ([33ada77](https://github.com/MustardSeedNetworks/stem/commit/33ada77765634860dfdebc08a8066fd864bd20bb))
* **deps:** update go dependencies ([#1619](https://github.com/MustardSeedNetworks/stem/issues/1619)) ([5464f5f](https://github.com/MustardSeedNetworks/stem/commit/5464f5f042d4a6e70fe780397dd4641719bcab9b))


### Miscellaneous

* **deps:** lock file maintenance ([#1618](https://github.com/MustardSeedNetworks/stem/issues/1618)) ([72d6409](https://github.com/MustardSeedNetworks/stem/commit/72d6409263c15e3cdaa7d5f083c3d76e1849dd0f))
* **deps:** migrate the UI test stack to vitest 5 ([#1623](https://github.com/MustardSeedNetworks/stem/issues/1623)) ([5ae65df](https://github.com/MustardSeedNetworks/stem/commit/5ae65df0e60f9ac74c0bae2723cb32ae06fdad77))
* **deps:** update dependency @biomejs/biome to v2.5.15 ([#1624](https://github.com/MustardSeedNetworks/stem/issues/1624)) ([3b8e73c](https://github.com/MustardSeedNetworks/stem/commit/3b8e73cc91fef25b59552ba3110c1927cc3d331b))
* **deps:** update npm to v12.2.0 ([#1625](https://github.com/MustardSeedNetworks/stem/issues/1625)) ([10e2321](https://github.com/MustardSeedNetworks/stem/commit/10e2321b6960074b9620f5af8bb50eebef8b593b))

## [0.26.9](https://github.com/MustardSeedNetworks/stem/compare/v0.26.8...v0.26.9) (2026-10-05)


### Bug Fixes

* **deps:** update module modernc.org/sqlite to v1.60.0 ([#1615](https://github.com/MustardSeedNetworks/stem/issues/1615)) ([55c7ef1](https://github.com/MustardSeedNetworks/stem/commit/55c7ef1863beb2649e9a8cbf7898fda0e0eda7aa))


### Miscellaneous

* **deps:** lock file maintenance ([#1616](https://github.com/MustardSeedNetworks/stem/issues/1616)) ([d36b4c4](https://github.com/MustardSeedNetworks/stem/commit/d36b4c44b464ee952f8dcc72fa981e8dd7537a2e))

## [0.26.8](https://github.com/MustardSeedNetworks/stem/compare/v0.26.7...v0.26.8) (2026-10-05)


### Bug Fixes

* **release:** keep the release a draft until every asset is on it ([#1612](https://github.com/MustardSeedNetworks/stem/issues/1612)) ([dec06d5](https://github.com/MustardSeedNetworks/stem/commit/dec06d50bca8c5f5a33d3bc9db9bf66bed01aa5b)), closes [#1611](https://github.com/MustardSeedNetworks/stem/issues/1611)


### Miscellaneous

* **deps:** lock file maintenance ([#1609](https://github.com/MustardSeedNetworks/stem/issues/1609)) ([889f78f](https://github.com/MustardSeedNetworks/stem/commit/889f78f60a5cdb07295c4acb7a9a0884f0278b02))
* **deps:** lock file maintenance ([#1613](https://github.com/MustardSeedNetworks/stem/issues/1613)) ([e3da0a3](https://github.com/MustardSeedNetworks/stem/commit/e3da0a38d93473f2aadcb8a80272d241a0af29af))
* **deps:** lock file maintenance ([#1614](https://github.com/MustardSeedNetworks/stem/issues/1614)) ([f0fee99](https://github.com/MustardSeedNetworks/stem/commit/f0fee991270fc97117560da0ce182db0512a95ca))

## [0.26.7](https://github.com/MustardSeedNetworks/stem/compare/v0.26.6...v0.26.7) (2026-10-05)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.104.0 ([#1536](https://github.com/MustardSeedNetworks/stem/issues/1536)) ([0586d7b](https://github.com/MustardSeedNetworks/stem/commit/0586d7b532efb73ff907f51b631937b54ecfd570))
* **deps:** update dependency react-hook-form to v7.89.0 ([#1539](https://github.com/MustardSeedNetworks/stem/issues/1539)) ([02bbc40](https://github.com/MustardSeedNetworks/stem/commit/02bbc4094662cfbb4489bbce37cdacc8171f1c78))


### Continuous Integration

* **release:** skip release-please while the release PR is queued ([#1607](https://github.com/MustardSeedNetworks/stem/issues/1607)) ([4261feb](https://github.com/MustardSeedNetworks/stem/commit/4261febe8a167b017bb1d267d5d81ac6e80c9867))

## [0.26.6](https://github.com/MustardSeedNetworks/stem/compare/v0.26.5...v0.26.6) (2026-10-04)


### Code Refactoring

* **ui:** type component props directly instead of FC&lt;&gt; ([#1603](https://github.com/MustardSeedNetworks/stem/issues/1603)) ([0080279](https://github.com/MustardSeedNetworks/stem/commit/008027928edbd66b8675e62a5134d088f0678aed))


### Tests

* **e2e:** split route help walk into one test per route ([#1600](https://github.com/MustardSeedNetworks/stem/issues/1600)) ([04a673c](https://github.com/MustardSeedNetworks/stem/commit/04a673c64ede839d57b89c0d7837cba84a5c541f)), closes [#1440](https://github.com/MustardSeedNetworks/stem/issues/1440)

## [0.26.5](https://github.com/MustardSeedNetworks/stem/compare/v0.26.4...v0.26.5) (2026-10-04)


### Tests

* **ui:** cover the test-execution hook, test store and security page ([#1597](https://github.com/MustardSeedNetworks/stem/issues/1597)) ([979b772](https://github.com/MustardSeedNetworks/stem/commit/979b772da396014da495bcf4ac021baaa7e5427e))


### Miscellaneous

* **deps:** lock file maintenance ([#1598](https://github.com/MustardSeedNetworks/stem/issues/1598)) ([d228ab6](https://github.com/MustardSeedNetworks/stem/commit/d228ab68bfaf8d4c8d1765734e993018335f7a01))

## [0.26.4](https://github.com/MustardSeedNetworks/stem/compare/v0.26.3...v0.26.4) (2026-10-04)


### Bug Fixes

* **build:** put the C dataplane ABI into the cgo packages' cache keys ([#1595](https://github.com/MustardSeedNetworks/stem/issues/1595)) ([14236f9](https://github.com/MustardSeedNetworks/stem/commit/14236f96fb7f1b10730b00b515fcc8ab2f29a856)), closes [#1429](https://github.com/MustardSeedNetworks/stem/issues/1429)
* **lint:** anchor the clang-tidy header filter on project directories ([#1594](https://github.com/MustardSeedNetworks/stem/issues/1594)) ([105c0f1](https://github.com/MustardSeedNetworks/stem/commit/105c0f1d4bba5d223463e239a3ce40d8ea60419f)), closes [#1246](https://github.com/MustardSeedNetworks/stem/issues/1246)

## [0.26.3](https://github.com/MustardSeedNetworks/stem/compare/v0.26.2...v0.26.3) (2026-10-04)


### Bug Fixes

* **api:** answer a spent rate limit in the JSON error envelope ([#1589](https://github.com/MustardSeedNetworks/stem/issues/1589)) ([6f22475](https://github.com/MustardSeedNetworks/stem/commit/6f22475a02edc66d8a8f2a1ddb40e30a2136a47a)), closes [#1438](https://github.com/MustardSeedNetworks/stem/issues/1438)
* **i18n:** move the copy the tightened gate finds into the locale files ([#1592](https://github.com/MustardSeedNetworks/stem/issues/1592)) ([259dde0](https://github.com/MustardSeedNetworks/stem/commit/259dde023bcfb0be5cd8294db5e57b547cc6cbc8))


### Documentation

* **adr:** link the fleet API styles decision from the ADR index ([#1585](https://github.com/MustardSeedNetworks/stem/issues/1585)) ([a7a017c](https://github.com/MustardSeedNetworks/stem/commit/a7a017c6af8473c96b421e7966c6df15053519da))


### Miscellaneous

* **reachability:** baseline internal/authstate until AUTH-STEM wires it ([#1586](https://github.com/MustardSeedNetworks/stem/issues/1586)) ([406228b](https://github.com/MustardSeedNetworks/stem/commit/406228bab557c7b58b654535cb6f6a75bfbbd0c6)), closes [#1417](https://github.com/MustardSeedNetworks/stem/issues/1417)

## [0.26.2](https://github.com/MustardSeedNetworks/stem/compare/v0.26.1...v0.26.2) (2026-10-04)


### Bug Fixes

* **help:** make every stem test example runnable as written ([#1580](https://github.com/MustardSeedNetworks/stem/issues/1580)) ([a1dd3f6](https://github.com/MustardSeedNetworks/stem/commit/a1dd3f614acc12754dc59e5945891f4ab0ea5a79)), closes [#1435](https://github.com/MustardSeedNetworks/stem/issues/1435)


### Tests

* **auth:** make the custom token duration test immune to exp truncation ([#1584](https://github.com/MustardSeedNetworks/stem/issues/1584)) ([73f9880](https://github.com/MustardSeedNetworks/stem/commit/73f98801950fe67157406dcc34b9da65aec5e4e4)), closes [#1505](https://github.com/MustardSeedNetworks/stem/issues/1505)

## [0.26.1](https://github.com/MustardSeedNetworks/stem/compare/v0.26.0...v0.26.1) (2026-10-04)


### Continuous Integration

* **release:** eject a release PR whose changelog omits a commit it ships ([#1576](https://github.com/MustardSeedNetworks/stem/issues/1576)) ([be7abaf](https://github.com/MustardSeedNetworks/stem/commit/be7abafaeed38ac2a84ecd524008ebce98838ce3))

## [0.26.0](https://github.com/MustardSeedNetworks/stem/compare/v0.25.10...v0.26.0) (2026-10-04)


### Features

* **dataplane:** AF_XDP test master reads every receive queue ([#1571](https://github.com/MustardSeedNetworks/stem/issues/1571)) ([a4a73c2](https://github.com/MustardSeedNetworks/stem/commit/a4a73c28d365cc46b859809fef1904bfcb615d22)), closes [#1533](https://github.com/MustardSeedNetworks/stem/issues/1533)


### Continuous Integration

* **release:** declare the artifacts each release publishes ([#1574](https://github.com/MustardSeedNetworks/stem/issues/1574)) ([e65fd21](https://github.com/MustardSeedNetworks/stem/commit/e65fd21b42a45d7b989eabb06e7508742ee8dc1e)), closes [#1573](https://github.com/MustardSeedNetworks/stem/issues/1573)


### Miscellaneous

* **deps:** lock file maintenance ([#1572](https://github.com/MustardSeedNetworks/stem/issues/1572)) ([bd7af82](https://github.com/MustardSeedNetworks/stem/commit/bd7af823399b32bc0668921e706ca0aeb244e1d6))

## [0.25.10](https://github.com/MustardSeedNetworks/stem/compare/v0.25.9...v0.25.10) (2026-10-04)


### Bug Fixes

* **cli:** bind stem web to --host and refuse a busy explicit --port ([#1568](https://github.com/MustardSeedNetworks/stem/issues/1568)) ([3d15d75](https://github.com/MustardSeedNetworks/stem/commit/3d15d75a99eb4228609365c1a74a58ffb4004521)), closes [#1437](https://github.com/MustardSeedNetworks/stem/issues/1437)
* **deps:** update module github.com/mustardseednetworks/foundation to v0.7.0 ([#1566](https://github.com/MustardSeedNetworks/stem/issues/1566)) ([c114a5b](https://github.com/MustardSeedNetworks/stem/commit/c114a5b1499cf13e060f9104260f0a96f8d856f2))

## [0.25.9](https://github.com/MustardSeedNetworks/stem/compare/v0.25.8...v0.25.9) (2026-10-04)


### Bug Fixes

* **cli:** send only the config block each test type reads ([#1561](https://github.com/MustardSeedNetworks/stem/issues/1561)) ([a300207](https://github.com/MustardSeedNetworks/stem/commit/a300207beb618692e8f40b389c7e82b004bc44b0)), closes [#1412](https://github.com/MustardSeedNetworks/stem/issues/1412)
* **reflector:** reflect every signature the test master sends ([#1564](https://github.com/MustardSeedNetworks/stem/issues/1564)) ([306b387](https://github.com/MustardSeedNetworks/stem/commit/306b38738e43465d9ba084e6ea889534767edc0d)), closes [#1531](https://github.com/MustardSeedNetworks/stem/issues/1531)

## [0.25.8](https://github.com/MustardSeedNetworks/stem/compare/v0.25.7...v0.25.8) (2026-10-03)


### Bug Fixes

* **dataplane:** leave the FCS to the NIC on the custom and Y.1564 paths ([#1558](https://github.com/MustardSeedNetworks/stem/issues/1558)) ([c374242](https://github.com/MustardSeedNetworks/stem/commit/c374242352b3cb67646285221ba62f50be5165b3)), closes [#1265](https://github.com/MustardSeedNetworks/stem/issues/1265)


### Miscellaneous

* **deps:** lock file maintenance ([#1557](https://github.com/MustardSeedNetworks/stem/issues/1557)) ([05bd061](https://github.com/MustardSeedNetworks/stem/commit/05bd061301fffba303c1dc8fe3d63353057befaf))

## [0.25.7](https://github.com/MustardSeedNetworks/stem/compare/v0.25.6...v0.25.7) (2026-10-03)


### Bug Fixes

* **rfc2544:** fail latency, frame loss and back-to-back when nothing came back ([#1552](https://github.com/MustardSeedNetworks/stem/issues/1552)) ([1389562](https://github.com/MustardSeedNetworks/stem/commit/13895624ee034b1524f9912d2479204d65442620)), closes [#1275](https://github.com/MustardSeedNetworks/stem/issues/1275)
* **ui:** stop a late 401 from refreshing twice and signing the user out ([#1554](https://github.com/MustardSeedNetworks/stem/issues/1554)) ([6ce871e](https://github.com/MustardSeedNetworks/stem/commit/6ce871eb02a556d763717773bc9884d827cdcb9e)), closes [#1455](https://github.com/MustardSeedNetworks/stem/issues/1455)

## [0.25.6](https://github.com/MustardSeedNetworks/stem/compare/v0.25.5...v0.25.6) (2026-10-03)


### Bug Fixes

* **y1564:** count only frames sent inside the measured window ([#1546](https://github.com/MustardSeedNetworks/stem/issues/1546)) ([75db651](https://github.com/MustardSeedNetworks/stem/commit/75db6519315186d24036e9830b377b3365e47435)), closes [#1457](https://github.com/MustardSeedNetworks/stem/issues/1457)


### Miscellaneous

* **deps:** lock file maintenance ([#1549](https://github.com/MustardSeedNetworks/stem/issues/1549)) ([c77dd19](https://github.com/MustardSeedNetworks/stem/commit/c77dd19a7044592f30bca0bc816e931c83b99939))

## [0.25.5](https://github.com/MustardSeedNetworks/stem/compare/v0.25.4...v0.25.5) (2026-10-03)


### Bug Fixes

* **deps:** update module github.com/mustardseednetworks/foundation to v0.6.3 ([#1538](https://github.com/MustardSeedNetworks/stem/issues/1538)) ([7e717f4](https://github.com/MustardSeedNetworks/stem/commit/7e717f45a6b378bc650139ac7a126a4e4f9c1fb2))


### Tests

* **e2e:** give each desktop-density route its own test budget ([#1547](https://github.com/MustardSeedNetworks/stem/issues/1547)) ([72d1772](https://github.com/MustardSeedNetworks/stem/commit/72d17729220da5d8d1a9e93e996b0d5b626431ed)), closes [#1480](https://github.com/MustardSeedNetworks/stem/issues/1480)

## [0.25.4](https://github.com/MustardSeedNetworks/stem/compare/v0.25.3...v0.25.4) (2026-10-03)


### Bug Fixes

* **y1564:** fail a step that transmitted no frames ([#1540](https://github.com/MustardSeedNetworks/stem/issues/1540)) ([95ceec2](https://github.com/MustardSeedNetworks/stem/commit/95ceec217d9a38719d907c72379b8d8ce8ded20c)), closes [#1482](https://github.com/MustardSeedNetworks/stem/issues/1482)


### Miscellaneous

* **deps:** lock file maintenance ([#1544](https://github.com/MustardSeedNetworks/stem/issues/1544)) ([b70fc91](https://github.com/MustardSeedNetworks/stem/commit/b70fc91ffbfa482f9d224bbcf56ce8cf1f244af2))

## [0.25.3](https://github.com/MustardSeedNetworks/stem/compare/v0.25.2...v0.25.3) (2026-10-03)


### Bug Fixes

* **ci:** drop ts-prune, which pulls an unpatched braces advisory ([#1542](https://github.com/MustardSeedNetworks/stem/issues/1542)) ([42f07b5](https://github.com/MustardSeedNetworks/stem/commit/42f07b51d05ed9d686611dc0d5e5a1f2323bfe11))
* **dataplane:** let the AF_XDP test master receive reflected frames ([#1534](https://github.com/MustardSeedNetworks/stem/issues/1534)) ([decc274](https://github.com/MustardSeedNetworks/stem/commit/decc274b48d884cf6e5ad378c5313f2396c97200)), closes [#1328](https://github.com/MustardSeedNetworks/stem/issues/1328)


### Continuous Integration

* **e2e:** run WebKit on Ubuntu 26.04 to avoid bundled libsoup 3.6.5 ([#1529](https://github.com/MustardSeedNetworks/stem/issues/1529)) ([36c35e8](https://github.com/MustardSeedNetworks/stem/commit/36c35e8b6b229032e70e94805e67ad7f601b7058))


### Miscellaneous

* **deps:** lock file maintenance ([#1537](https://github.com/MustardSeedNetworks/stem/issues/1537)) ([7097993](https://github.com/MustardSeedNetworks/stem/commit/7097993c3d010f21b820ac5fba332d2cf28c9a55))

## [0.25.2](https://github.com/MustardSeedNetworks/stem/compare/v0.25.1...v0.25.2) (2026-10-02)


### Miscellaneous

* **deps:** lock file maintenance ([#1526](https://github.com/MustardSeedNetworks/stem/issues/1526)) ([0ae27cf](https://github.com/MustardSeedNetworks/stem/commit/0ae27cf054f77a5bf250eadb6a2372f17d107abc))

## [0.25.1](https://github.com/MustardSeedNetworks/stem/compare/v0.25.0...v0.25.1) (2026-10-02)


### Bug Fixes

* **ui:** stop the focus trap's late first-frame focus taking focus back ([#1524](https://github.com/MustardSeedNetworks/stem/issues/1524)) ([040c5cb](https://github.com/MustardSeedNetworks/stem/commit/040c5cbb126de77583ea866979f04b94194bdb29)), closes [#1372](https://github.com/MustardSeedNetworks/stem/issues/1372)

## [0.25.0](https://github.com/MustardSeedNetworks/stem/compare/v0.24.169...v0.25.0) (2026-10-02)


### Features

* **make:** add validate-touched, the targeted inner loop ([#1520](https://github.com/MustardSeedNetworks/stem/issues/1520)) ([8dbad65](https://github.com/MustardSeedNetworks/stem/commit/8dbad65516364ce0f8be17dc2129ab551eab9c5e)), closes [#1519](https://github.com/MustardSeedNetworks/stem/issues/1519)


### Bug Fixes

* **lint:** enforce domain-layer direction over services and reflector ([#1523](https://github.com/MustardSeedNetworks/stem/issues/1523)) ([5925684](https://github.com/MustardSeedNetworks/stem/commit/5925684f97a49279a6959e935d18ceed192c00bb)), closes [#1522](https://github.com/MustardSeedNetworks/stem/issues/1522)

## [0.24.169](https://github.com/MustardSeedNetworks/stem/compare/v0.24.168...v0.24.169) (2026-10-01)


### Miscellaneous

* **deps:** lock file maintenance ([#1516](https://github.com/MustardSeedNetworks/stem/issues/1516)) ([f75c975](https://github.com/MustardSeedNetworks/stem/commit/f75c975716c1cc71318c4f9b631190b31a4cdcef))
* **deps:** lock file maintenance ([#1518](https://github.com/MustardSeedNetworks/stem/issues/1518)) ([83174ff](https://github.com/MustardSeedNetworks/stem/commit/83174ff5eb0579a804d9c2dacf7a3e266452e24b))

## [0.24.168](https://github.com/MustardSeedNetworks/stem/compare/v0.24.167...v0.24.168) (2026-10-01)


### Miscellaneous

* **deps:** lock file maintenance ([#1514](https://github.com/MustardSeedNetworks/stem/issues/1514)) ([9a749d2](https://github.com/MustardSeedNetworks/stem/commit/9a749d2ae58858e9a7799da92984c77416178430))
* **deps:** update dependency vite to v8.3.1 ([#1512](https://github.com/MustardSeedNetworks/stem/issues/1512)) ([067659a](https://github.com/MustardSeedNetworks/stem/commit/067659a03f0bf9d325d2db1c2780a9b051a24dd0))
* **deps:** update github/codeql-action action to v4.38.2 ([#1513](https://github.com/MustardSeedNetworks/stem/issues/1513)) ([e9e1a8d](https://github.com/MustardSeedNetworks/stem/commit/e9e1a8d1ddd48d6471bc5f8532dbdb0ff49ec83b))

## [0.24.167](https://github.com/MustardSeedNetworks/stem/compare/v0.24.166...v0.24.167) (2026-10-01)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.48.0 ([#1510](https://github.com/MustardSeedNetworks/stem/issues/1510)) ([8289fe9](https://github.com/MustardSeedNetworks/stem/commit/8289fe9b5ce25262bcaff409885bbefec20531d9))
* **ui:** translate the non-auth copy sites the i18n gate baselined ([#1508](https://github.com/MustardSeedNetworks/stem/issues/1508)) ([d2dbe61](https://github.com/MustardSeedNetworks/stem/commit/d2dbe61c98f7b0f311624eadf93d9f7decfdc371))


### Miscellaneous

* **deps:** lock file maintenance ([#1507](https://github.com/MustardSeedNetworks/stem/issues/1507)) ([5aa79bc](https://github.com/MustardSeedNetworks/stem/commit/5aa79bc6d5f3d5aa6d8cd3f2d4c3ecba97790036))
* **deps:** update dependency undici to v8.11.2 ([#1509](https://github.com/MustardSeedNetworks/stem/issues/1509)) ([fde04f9](https://github.com/MustardSeedNetworks/stem/commit/fde04f9a31ed4afa161e4e6b671cf26d71b38a62))

## [0.24.166](https://github.com/MustardSeedNetworks/stem/compare/v0.24.165...v0.24.166) (2026-09-30)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.103.2 ([#1501](https://github.com/MustardSeedNetworks/stem/issues/1501)) ([92666f2](https://github.com/MustardSeedNetworks/stem/commit/92666f29787047c78d943025a848591d04672909))


### Miscellaneous

* **deps:** update dependency jsdom to v30.1.1 ([#1500](https://github.com/MustardSeedNetworks/stem/issues/1500)) ([e555002](https://github.com/MustardSeedNetworks/stem/commit/e55500266441ab523509f4b4f21518cb98662581))

## [0.24.165](https://github.com/MustardSeedNetworks/stem/compare/v0.24.164...v0.24.165) (2026-09-27)


### Miscellaneous

* **deps:** lock file maintenance ([#1494](https://github.com/MustardSeedNetworks/stem/issues/1494)) ([03eb1d2](https://github.com/MustardSeedNetworks/stem/commit/03eb1d2775ddf66a1310c6fa67dc608677d0135b))

## [0.24.164](https://github.com/MustardSeedNetworks/stem/compare/v0.24.163...v0.24.164) (2026-09-26)


### Bug Fixes

* **security:** replace gosec G703 exclusion with os.Root confinement ([#1493](https://github.com/MustardSeedNetworks/stem/issues/1493)) ([4a024cc](https://github.com/MustardSeedNetworks/stem/commit/4a024cc51f36ad6e52cc57b7103680613e3143a6))


### Miscellaneous

* **release:** bump minor for feat: while below 1.0 ([#1490](https://github.com/MustardSeedNetworks/stem/issues/1490)) ([2d79b35](https://github.com/MustardSeedNetworks/stem/commit/2d79b35ff15f6e2ab350990114760c715ac7bfc3)), closes [#1489](https://github.com/MustardSeedNetworks/stem/issues/1489)

## [0.24.163](https://github.com/MustardSeedNetworks/stem/compare/v0.24.162...v0.24.163) (2026-09-26)


### Bug Fixes

* **ui:** drop variants on [@layer](https://github.com/layer) components classes and gate them ([#1485](https://github.com/MustardSeedNetworks/stem/issues/1485)) ([129cb29](https://github.com/MustardSeedNetworks/stem/commit/129cb294a24b6c5941398890f1a2f8e49bb70629)), closes [#1484](https://github.com/MustardSeedNetworks/stem/issues/1484)


### Continuous Integration

* **conformance:** pin the policy repo past the OIDC fix ([#1488](https://github.com/MustardSeedNetworks/stem/issues/1488)) ([b48cce3](https://github.com/MustardSeedNetworks/stem/commit/b48cce38ee4fef83d4ada33f4c021fb35f6ed5c8)), closes [#1487](https://github.com/MustardSeedNetworks/stem/issues/1487)

## [0.24.162](https://github.com/MustardSeedNetworks/stem/compare/v0.24.161...v0.24.162) (2026-09-26)


### Bug Fixes

* **api:** measure every selected frame size in RFC 2544 and Y.1564 steps ([#1483](https://github.com/MustardSeedNetworks/stem/issues/1483)) ([57b2b52](https://github.com/MustardSeedNetworks/stem/commit/57b2b524e2abd1375478c455c08bc4fb16b82e64)), closes [#1464](https://github.com/MustardSeedNetworks/stem/issues/1464)
* **rfc2544:** fail a throughput search that found no passing rate ([#1479](https://github.com/MustardSeedNetworks/stem/issues/1479)) ([849270b](https://github.com/MustardSeedNetworks/stem/commit/849270b22fd35161106a84022e262897e0b17952)), closes [#1466](https://github.com/MustardSeedNetworks/stem/issues/1466)

## [0.24.161](https://github.com/MustardSeedNetworks/stem/compare/v0.24.160...v0.24.161) (2026-09-26)


### Miscellaneous

* **deps:** bump toolchain to Go 1.27.1, Node 26.10.0, golangci-lint v2.14.0 ([#1475](https://github.com/MustardSeedNetworks/stem/issues/1475)) ([0dbba24](https://github.com/MustardSeedNetworks/stem/commit/0dbba24146412405dd2aeaba29eb49b6e8c33a02))
* **deps:** update dependency @types/node to v26.6.2 ([#1476](https://github.com/MustardSeedNetworks/stem/issues/1476)) ([e58df68](https://github.com/MustardSeedNetworks/stem/commit/e58df68a0fa3822a758e81d59b27b2e7180152e1))

## [0.24.160](https://github.com/MustardSeedNetworks/stem/compare/v0.24.159...v0.24.160) (2026-09-26)


### Bug Fixes

* **ui:** forward setValue writes from config forms to the run config ([#1472](https://github.com/MustardSeedNetworks/stem/issues/1472)) ([94edda9](https://github.com/MustardSeedNetworks/stem/commit/94edda938ab69755556dc22f46d338673f32b765)), closes [#1465](https://github.com/MustardSeedNetworks/stem/issues/1465)


### Miscellaneous

* **deps:** lock file maintenance ([#1470](https://github.com/MustardSeedNetworks/stem/issues/1470)) ([96640a2](https://github.com/MustardSeedNetworks/stem/commit/96640a2a5afea2b0c526fc4e42716518fbb2dbb9))

## [0.24.159](https://github.com/MustardSeedNetworks/stem/compare/v0.24.158...v0.24.159) (2026-09-25)


### Tests

* **e2e:** run a two-step plan from the UI against a real reflector ([#1467](https://github.com/MustardSeedNetworks/stem/issues/1467)) ([ed1fdd3](https://github.com/MustardSeedNetworks/stem/commit/ed1fdd30dc9e864c49a3a8ef36714afa768ca797)), closes [#1078](https://github.com/MustardSeedNetworks/stem/issues/1078)


### Miscellaneous

* **deps:** lock file maintenance ([#1468](https://github.com/MustardSeedNetworks/stem/issues/1468)) ([f503d00](https://github.com/MustardSeedNetworks/stem/commit/f503d00a957f5ba72b071379dad2d855961a98d1))

## [0.24.158](https://github.com/MustardSeedNetworks/stem/compare/v0.24.157...v0.24.158) (2026-09-25)


### Bug Fixes

* **y1564:** run Y.1564 on the context the daemon builds ([#1458](https://github.com/MustardSeedNetworks/stem/issues/1458)) ([35b7a31](https://github.com/MustardSeedNetworks/stem/commit/35b7a3102053045e100452f53395fd621afb3d56)), closes [#1411](https://github.com/MustardSeedNetworks/stem/issues/1411)


### Miscellaneous

* **deps:** lock file maintenance ([#1461](https://github.com/MustardSeedNetworks/stem/issues/1461)) ([aa0f457](https://github.com/MustardSeedNetworks/stem/commit/aa0f4578d11137cd5ecabf6bd3e15326c4982645))
* **deps:** update dependency @babel/core to v8.0.6 ([#1459](https://github.com/MustardSeedNetworks/stem/issues/1459)) ([6b1b4c1](https://github.com/MustardSeedNetworks/stem/commit/6b1b4c12873a206becabf5f7301ee0c07dff9ae0))
* **deps:** update github/codeql-action action to v4.38.1 ([#1460](https://github.com/MustardSeedNetworks/stem/issues/1460)) ([1789ab4](https://github.com/MustardSeedNetworks/stem/commit/1789ab48b934984376726f5de2529756da98bb04))

## [0.24.157](https://github.com/MustardSeedNetworks/stem/compare/v0.24.156...v0.24.157) (2026-09-25)


### Bug Fixes

* **tls:** log a replaced self-signed certificate (foundation v0.6.0) ([#1453](https://github.com/MustardSeedNetworks/stem/issues/1453)) ([1f11e51](https://github.com/MustardSeedNetworks/stem/commit/1f11e5101ea7818f3debd5674cda6423d2397050)), closes [#1452](https://github.com/MustardSeedNetworks/stem/issues/1452)
* **ui:** recolour module accents in a colour-blind-safe palette ([#1454](https://github.com/MustardSeedNetworks/stem/issues/1454)) ([ce9d3ce](https://github.com/MustardSeedNetworks/stem/commit/ce9d3cee783d05edbf93fb29a51f845094dc2ea2)), closes [#1269](https://github.com/MustardSeedNetworks/stem/issues/1269)

## [0.24.156](https://github.com/MustardSeedNetworks/stem/compare/v0.24.155...v0.24.156) (2026-09-25)


### Features

* **ui:** export test history as CSV and JSON ([#1451](https://github.com/MustardSeedNetworks/stem/issues/1451)) ([bf1ab69](https://github.com/MustardSeedNetworks/stem/commit/bf1ab69827b94c4c16bc8179154417030e44fe1c)), closes [#1262](https://github.com/MustardSeedNetworks/stem/issues/1262)


### Bug Fixes

* **rfc2544:** judge a trial's loss before its generator limit ([#1449](https://github.com/MustardSeedNetworks/stem/issues/1449)) ([b7a1e36](https://github.com/MustardSeedNetworks/stem/commit/b7a1e362260dd9cae5f3ff76e43bba2bd48ac491)), closes [#1446](https://github.com/MustardSeedNetworks/stem/issues/1446)

## [0.24.155](https://github.com/MustardSeedNetworks/stem/compare/v0.24.154...v0.24.155) (2026-09-25)


### Code Refactoring

* **ui:** move every raw btn button onto the shared Button ([#1443](https://github.com/MustardSeedNetworks/stem/issues/1443)) ([74d6114](https://github.com/MustardSeedNetworks/stem/commit/74d6114228a062acd5b3de824b01c2c17d8a5c84)), closes [#1261](https://github.com/MustardSeedNetworks/stem/issues/1261)


### Miscellaneous

* **deps:** lock file maintenance ([#1444](https://github.com/MustardSeedNetworks/stem/issues/1444)) ([9e1934b](https://github.com/MustardSeedNetworks/stem/commit/9e1934b5b97530b0467503b0158658066b8e946c))

## [0.24.154](https://github.com/MustardSeedNetworks/stem/compare/v0.24.153...v0.24.154) (2026-09-25)


### Bug Fixes

* **cli:** surface the daemon's refusal and document --peer ([#1434](https://github.com/MustardSeedNetworks/stem/issues/1434)) ([72c0465](https://github.com/MustardSeedNetworks/stem/commit/72c04657db0052b426ca3b40247496c801d07595))
* **ui:** per-route document titles, module eyebrows, OS theme default ([#1439](https://github.com/MustardSeedNetworks/stem/issues/1439)) ([f1d0bed](https://github.com/MustardSeedNetworks/stem/commit/f1d0bed1fb775af9dc57510e025a55de3b68cbd0)), closes [#1260](https://github.com/MustardSeedNetworks/stem/issues/1260)

## [0.24.153](https://github.com/MustardSeedNetworks/stem/compare/v0.24.152...v0.24.153) (2026-09-24)


### Miscellaneous

* **deps:** lock file maintenance ([#1431](https://github.com/MustardSeedNetworks/stem/issues/1431)) ([6fe5a46](https://github.com/MustardSeedNetworks/stem/commit/6fe5a462067df66a2e9d62b65c70cb5bd7cafbce))
* **deps:** lock file maintenance ([#1433](https://github.com/MustardSeedNetworks/stem/issues/1433)) ([dbff618](https://github.com/MustardSeedNetworks/stem/commit/dbff618c5ac0d4991feeaf896dd2254b80c52a38))

## [0.24.152](https://github.com/MustardSeedNetworks/stem/compare/v0.24.151...v0.24.152) (2026-09-24)


### Bug Fixes

* **dataplane:** include rfc2544.h in the cgo preambles instead of redeclaring it ([#1427](https://github.com/MustardSeedNetworks/stem/issues/1427)) ([5cc2ce6](https://github.com/MustardSeedNetworks/stem/commit/5cc2ce67cdc3c339f3bb11d2cbc87bff6a777b59)), closes [#1240](https://github.com/MustardSeedNetworks/stem/issues/1240)
* **ui:** re-copy canonical msn-shared.css with the status pill text tokens ([#1426](https://github.com/MustardSeedNetworks/stem/issues/1426)) ([b26a955](https://github.com/MustardSeedNetworks/stem/commit/b26a955f027e1594c519a751e0c2b26f0edebfe4)), closes [#1425](https://github.com/MustardSeedNetworks/stem/issues/1425)


### Miscellaneous

* **deps:** lock file maintenance ([#1428](https://github.com/MustardSeedNetworks/stem/issues/1428)) ([8f107a3](https://github.com/MustardSeedNetworks/stem/commit/8f107a335e58f9a44da96ff0f46384dee9856355))

## [0.24.151](https://github.com/MustardSeedNetworks/stem/compare/v0.24.150...v0.24.151) (2026-09-24)


### Bug Fixes

* **auth:** start unclaimed and persist the first-run credential ([#1422](https://github.com/MustardSeedNetworks/stem/issues/1422)) ([ed74984](https://github.com/MustardSeedNetworks/stem/commit/ed749844a09a1cba0850ea752330eb854af4b1b4))


### Miscellaneous

* **deps:** lock file maintenance ([#1423](https://github.com/MustardSeedNetworks/stem/issues/1423)) ([ff49b67](https://github.com/MustardSeedNetworks/stem/commit/ff49b6746b8d3ee8db67acb0505f9327edbaeb32))

## [0.24.150](https://github.com/MustardSeedNetworks/stem/compare/v0.24.149...v0.24.150) (2026-09-24)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.47.0 ([#1419](https://github.com/MustardSeedNetworks/stem/issues/1419)) ([45abcea](https://github.com/MustardSeedNetworks/stem/commit/45abcea15ae0fed53a34d0eff7c48fa3a5048a02))
* **rfc2889:** report the measured forwarding rate, not the offered rate ([#1418](https://github.com/MustardSeedNetworks/stem/issues/1418)) ([9d33d14](https://github.com/MustardSeedNetworks/stem/commit/9d33d1463057bb103bd95eeaca365d569ca88d86))

## [0.24.149](https://github.com/MustardSeedNetworks/stem/compare/v0.24.148...v0.24.149) (2026-09-24)


### Bug Fixes

* **dataplane:** stop the AF_PACKET generator blocking on every receive poll ([#1413](https://github.com/MustardSeedNetworks/stem/issues/1413)) ([66e97ee](https://github.com/MustardSeedNetworks/stem/commit/66e97ee888a94af836835dafd61185200dc95302)), closes [#1239](https://github.com/MustardSeedNetworks/stem/issues/1239)
* **reflector:** keep the daemon's credentials across reflector runs ([#1415](https://github.com/MustardSeedNetworks/stem/issues/1415)) ([b2da5bb](https://github.com/MustardSeedNetworks/stem/commit/b2da5bbe22ef1d9c9c1c72c17a1f6b4864a8bec7)), closes [#1231](https://github.com/MustardSeedNetworks/stem/issues/1231)

## [0.24.148](https://github.com/MustardSeedNetworks/stem/compare/v0.24.147...v0.24.148) (2026-09-24)


### Bug Fixes

* **ui:** give pill text a -strong token measured on its own wash ([#1408](https://github.com/MustardSeedNetworks/stem/issues/1408)) ([5d90c02](https://github.com/MustardSeedNetworks/stem/commit/5d90c02532f7ffa4a940f386f7c221d8b114ed9a))


### Miscellaneous

* **deps:** update dependency jsdom to v30.1.0 ([#1409](https://github.com/MustardSeedNetworks/stem/issues/1409)) ([701e258](https://github.com/MustardSeedNetworks/stem/commit/701e258d430f65d8a6e65585b7beda4bf733cc19))

## [0.24.147](https://github.com/MustardSeedNetworks/stem/compare/v0.24.146...v0.24.147) (2026-09-23)


### Features

* **auth:** define protected principal state records ([#1402](https://github.com/MustardSeedNetworks/stem/issues/1402)) ([958edbc](https://github.com/MustardSeedNetworks/stem/commit/958edbc9c7fe7d923ae986e2c233219ce1936067))


### Miscellaneous

* **deps:** lock file maintenance ([#1401](https://github.com/MustardSeedNetworks/stem/issues/1401)) ([d5e8eb1](https://github.com/MustardSeedNetworks/stem/commit/d5e8eb166b97a8d6d9d14db69d156c3e8422b95f))

## [0.24.146](https://github.com/MustardSeedNetworks/stem/compare/v0.24.145...v0.24.146) (2026-09-23)


### Miscellaneous

* **deps:** lock file maintenance ([#1396](https://github.com/MustardSeedNetworks/stem/issues/1396)) ([a378ef1](https://github.com/MustardSeedNetworks/stem/commit/a378ef1d1bfe8d680641928c53c7c01dfcb52624))
* **deps:** update dependency markdownlint-cli2 to v0.23.3 ([#1395](https://github.com/MustardSeedNetworks/stem/issues/1395)) ([6dee415](https://github.com/MustardSeedNetworks/stem/commit/6dee4152e8710d1f7f76ff21b5f6724fe4aa0eaa))

## [0.24.145](https://github.com/MustardSeedNetworks/stem/compare/v0.24.144...v0.24.145) (2026-09-23)


### Features

* **auth:** add protected state publication ([#1394](https://github.com/MustardSeedNetworks/stem/issues/1394)) ([752fbf9](https://github.com/MustardSeedNetworks/stem/commit/752fbf9ec9d7b611439b3f2ce902d2cd35d13ea8))


### Miscellaneous

* **deps:** lock file maintenance ([#1392](https://github.com/MustardSeedNetworks/stem/issues/1392)) ([66df352](https://github.com/MustardSeedNetworks/stem/commit/66df3521ff360a18119d0d3c39894f291780e232))

## [0.24.144](https://github.com/MustardSeedNetworks/stem/compare/v0.24.143...v0.24.144) (2026-09-23)


### Bug Fixes

* **ci:** only arm the release PR when it still describes main ([#1343](https://github.com/MustardSeedNetworks/stem/issues/1343)) ([9e72609](https://github.com/MustardSeedNetworks/stem/commit/9e7260959dc0548d07c105b4a5b9e029b2b4200c)), closes [#1342](https://github.com/MustardSeedNetworks/stem/issues/1342)


### Miscellaneous

* **deps:** update node.js to v26.9.0 ([#1390](https://github.com/MustardSeedNetworks/stem/issues/1390)) ([2a1102a](https://github.com/MustardSeedNetworks/stem/commit/2a1102a409027eaae3bfd8f65c192f181c354e52))

## [0.24.143](https://github.com/MustardSeedNetworks/stem/compare/v0.24.142...v0.24.143) (2026-09-23)


### Miscellaneous

* **deps:** lock file maintenance ([#1346](https://github.com/MustardSeedNetworks/stem/issues/1346)) ([d67d50a](https://github.com/MustardSeedNetworks/stem/commit/d67d50ae236161098096230d179fb9f81d38bd65))
* **deps:** lock file maintenance ([#1389](https://github.com/MustardSeedNetworks/stem/issues/1389)) ([00d1e04](https://github.com/MustardSeedNetworks/stem/commit/00d1e04cccd187004a6da067b99cdb389452f9ea))

## [0.24.142](https://github.com/MustardSeedNetworks/stem/compare/v0.24.141...v0.24.142) (2026-09-22)


### Bug Fixes

* **ci:** lock dead-code dependencies ([#1385](https://github.com/MustardSeedNetworks/stem/issues/1385)) ([28ca350](https://github.com/MustardSeedNetworks/stem/commit/28ca350b44b83f3c8f686b7ea61cbaab18edf898))


### Tests

* **ui:** remove the CSRF refresh response race ([#1386](https://github.com/MustardSeedNetworks/stem/issues/1386)) ([4696181](https://github.com/MustardSeedNetworks/stem/commit/4696181cfc897646375862f5914b1a4f65bbd7ad))

## [0.24.141](https://github.com/MustardSeedNetworks/stem/compare/v0.24.140...v0.24.141) (2026-09-22)


### Bug Fixes

* **deps:** update dependency react-router to v8.4.0 ([#1382](https://github.com/MustardSeedNetworks/stem/issues/1382)) ([97711bd](https://github.com/MustardSeedNetworks/stem/commit/97711bdef9f7e7b2ae52f7e5dfd467adba11dd5c))
* **deps:** update module modernc.org/sqlite to v1.59.0 ([#1383](https://github.com/MustardSeedNetworks/stem/issues/1383)) ([61b3ea2](https://github.com/MustardSeedNetworks/stem/commit/61b3ea27fe20077655444a9e88be471e7eab9ac1))


### Miscellaneous

* **deps:** update commitlint monorepo to v21.2.3 ([#1381](https://github.com/MustardSeedNetworks/stem/issues/1381)) ([ffa8a2b](https://github.com/MustardSeedNetworks/stem/commit/ffa8a2bdb2fd79fba7effdbb3c3de2fc00b7abaf))

## [0.24.140](https://github.com/MustardSeedNetworks/stem/compare/v0.24.139...v0.24.140) (2026-09-22)


### Miscellaneous

* **deps:** update dependency fast-uri to v4.2.1 ([#1379](https://github.com/MustardSeedNetworks/stem/issues/1379)) ([3449bec](https://github.com/MustardSeedNetworks/stem/commit/3449bec37c291ae8ffc0c4fc63024fa721a84559))

## [0.24.139](https://github.com/MustardSeedNetworks/stem/compare/v0.24.138...v0.24.139) (2026-09-21)


### Miscellaneous

* **deps:** update dependency fast-uri to v4.2.0 ([#1377](https://github.com/MustardSeedNetworks/stem/issues/1377)) ([816466a](https://github.com/MustardSeedNetworks/stem/commit/816466a1c6380993bb7fd5acb329e7577ac80d72))

## [0.24.138](https://github.com/MustardSeedNetworks/stem/compare/v0.24.137...v0.24.138) (2026-09-20)


### Bug Fixes

* **deps:** update dependency react-i18next to v17.0.14 ([#1375](https://github.com/MustardSeedNetworks/stem/issues/1375)) ([43b7df0](https://github.com/MustardSeedNetworks/stem/commit/43b7df03b735ade04af0cee58dfe6a55a9e10e44))


### Miscellaneous

* **deps:** update dependency @testing-library/dom to v10.4.2 ([#1374](https://github.com/MustardSeedNetworks/stem/issues/1374)) ([0ea04e9](https://github.com/MustardSeedNetworks/stem/commit/0ea04e924f474c866317e07520e3890753904e33))

## [0.24.137](https://github.com/MustardSeedNetworks/stem/compare/v0.24.136...v0.24.137) (2026-09-20)


### Features

* **ui:** a Pro module on Free pitches itself before the run, not after it ([#1371](https://github.com/MustardSeedNetworks/stem/issues/1371)) ([c918946](https://github.com/MustardSeedNetworks/stem/commit/c918946a899535eb89b72e67f6efcfdc7994b678)), closes [#1283](https://github.com/MustardSeedNetworks/stem/issues/1283)


### Continuous Integration

* run the macOS and Windows backend jobs once per commit ([#1370](https://github.com/MustardSeedNetworks/stem/issues/1370)) ([fa86a69](https://github.com/MustardSeedNetworks/stem/commit/fa86a695f22e25b23b403748bbf8474e5586c0ed)), closes [#1369](https://github.com/MustardSeedNetworks/stem/issues/1369)

## [0.24.136](https://github.com/MustardSeedNetworks/stem/compare/v0.24.135...v0.24.136) (2026-09-20)


### Miscellaneous

* **deps:** update dependency js-yaml to v5.4.2 ([#1367](https://github.com/MustardSeedNetworks/stem/issues/1367)) ([4e9b6c0](https://github.com/MustardSeedNetworks/stem/commit/4e9b6c041463dab3ac7c6235e17e0ab3ce8c44fc))
* **lint:** bump the Linux lint image tag and assert its golangci version ([#1366](https://github.com/MustardSeedNetworks/stem/issues/1366)) ([80a07e9](https://github.com/MustardSeedNetworks/stem/commit/80a07e90a2a097bbe5838d60d1ad705eab13d55c)), closes [#1338](https://github.com/MustardSeedNetworks/stem/issues/1338)

## [0.24.135](https://github.com/MustardSeedNetworks/stem/compare/v0.24.134...v0.24.135) (2026-09-19)


### Bug Fixes

* **deps:** update dependency tailwind-merge to v3.7.0 ([#1363](https://github.com/MustardSeedNetworks/stem/issues/1363)) ([0ea20e4](https://github.com/MustardSeedNetworks/stem/commit/0ea20e414bae4f5e42ac178bcd2d0fc54103369d))


### Miscellaneous

* delete dead packaging, phantom licence knob, unreachable multiport C ([#1364](https://github.com/MustardSeedNetworks/stem/issues/1364)) ([3277347](https://github.com/MustardSeedNetworks/stem/commit/32773473de690460dbaf8ff4239789d2febe6aea)), closes [#1255](https://github.com/MustardSeedNetworks/stem/issues/1255)

## [0.24.134](https://github.com/MustardSeedNetworks/stem/compare/v0.24.133...v0.24.134) (2026-09-19)


### Bug Fixes

* **deps:** update dependency react-hook-form to v7.88.0 ([#1360](https://github.com/MustardSeedNetworks/stem/issues/1360)) ([a17985b](https://github.com/MustardSeedNetworks/stem/commit/a17985b04fe6cfec972ac84d4526200d74de2b56))


### Miscellaneous

* **deps:** update dependency @biomejs/biome to v2.5.14 ([#1362](https://github.com/MustardSeedNetworks/stem/issues/1362)) ([d54c34a](https://github.com/MustardSeedNetworks/stem/commit/d54c34ac0ca4bd0f8b6a736f513e1b179cc58739))

## [0.24.133](https://github.com/MustardSeedNetworks/stem/compare/v0.24.132...v0.24.133) (2026-09-18)


### Features

* **ui:** one top-of-shell pattern — the rail carries the chrome ([#1358](https://github.com/MustardSeedNetworks/stem/issues/1358)) ([84bd3be](https://github.com/MustardSeedNetworks/stem/commit/84bd3beb14015f8144b4600e8c02b7f278605dd7))


### Bug Fixes

* **api:** record when a run started, finished and how long it took ([#1356](https://github.com/MustardSeedNetworks/stem/issues/1356)) ([cc51ca2](https://github.com/MustardSeedNetworks/stem/commit/cc51ca2160625ce51527586f5deea378a7c431d5))


### Miscellaneous

* **deps:** update pre-commit hook pre-commit/mirrors-clang-format to v23.1.1 ([#1359](https://github.com/MustardSeedNetworks/stem/issues/1359)) ([58d4ce5](https://github.com/MustardSeedNetworks/stem/commit/58d4ce5965e460115a3ab7d48ae44f745577c257))

## [0.24.132](https://github.com/MustardSeedNetworks/stem/compare/v0.24.131...v0.24.132) (2026-09-18)


### Bug Fixes

* **ui:** refresh the access token on a role switch and passkey enrolment ([#1353](https://github.com/MustardSeedNetworks/stem/issues/1353)) ([1ca0f82](https://github.com/MustardSeedNetworks/stem/commit/1ca0f82dfc26a482e0998cc61816e0648e2ecf1f))


### Miscellaneous

* **deps:** update dependency fast-uri to v4.1.5 ([#1354](https://github.com/MustardSeedNetworks/stem/issues/1354)) ([4a107e5](https://github.com/MustardSeedNetworks/stem/commit/4a107e5d80d5729ae866980a2ca48d52bc9977fd))

## [0.24.131](https://github.com/MustardSeedNetworks/stem/compare/v0.24.130...v0.24.131) (2026-09-18)


### Bug Fixes

* **daemon:** supervise the dataplane goroutines and lock the data directory ([#1351](https://github.com/MustardSeedNetworks/stem/issues/1351)) ([2853812](https://github.com/MustardSeedNetworks/stem/commit/285381222d8a508338ecf5fe3856676c999993ac))


### Code Refactoring

* **i18n:** move stem locales to internal/i18n/locales to match the fleet ([#1349](https://github.com/MustardSeedNetworks/stem/issues/1349)) ([9802712](https://github.com/MustardSeedNetworks/stem/commit/98027127cdbb798f402a3dddc3099636ecd52035))

## [0.24.130](https://github.com/MustardSeedNetworks/stem/compare/v0.24.129...v0.24.130) (2026-09-17)


### Bug Fixes

* **types:** generate the response DTOs the UI reads, delete the dead executor path ([#1334](https://github.com/MustardSeedNetworks/stem/issues/1334)) ([f6d2f46](https://github.com/MustardSeedNetworks/stem/commit/f6d2f46a8368f179e63d1b0c12f83d607d3c6166))
* **ui:** the product is Stem, not "The Stem" ([#1267](https://github.com/MustardSeedNetworks/stem/issues/1267)) ([#1344](https://github.com/MustardSeedNetworks/stem/issues/1344)) ([c5eff81](https://github.com/MustardSeedNetworks/stem/commit/c5eff81d30ccabd3a5bff7d05446b5cccb4fbd97))


### Tests

* **api:** drop two stale runModuleTest references left by [#1332](https://github.com/MustardSeedNetworks/stem/issues/1332) ([#1339](https://github.com/MustardSeedNetworks/stem/issues/1339)) ([e00bd67](https://github.com/MustardSeedNetworks/stem/commit/e00bd677c254922021a0d9aca93518e78210f5f8))


### Miscellaneous

* **deps:** lock file maintenance ([#1340](https://github.com/MustardSeedNetworks/stem/issues/1340)) ([dee4865](https://github.com/MustardSeedNetworks/stem/commit/dee4865824ba247a554a1f392dff7fa1cfd7b04b))
* **deps:** update dependency @babel/core to v8.0.5 ([#1345](https://github.com/MustardSeedNetworks/stem/issues/1345)) ([8c89b5e](https://github.com/MustardSeedNetworks/stem/commit/8c89b5e0c0adc88dd9f497824e83212d0d0c3272))

## [0.24.129](https://github.com/MustardSeedNetworks/stem/compare/v0.24.128...v0.24.129) (2026-09-17)


### Bug Fixes

* **ui:** route MFA through authFetch and delete the dead profile store ([#1327](https://github.com/MustardSeedNetworks/stem/issues/1327)) ([007bea6](https://github.com/MustardSeedNetworks/stem/commit/007bea6b40c2b942e1e3712ce3fb20668d8b5e79)), closes [#1253](https://github.com/MustardSeedNetworks/stem/issues/1253)


### Miscellaneous

* **deps:** update github actions ([#1298](https://github.com/MustardSeedNetworks/stem/issues/1298)) ([05f29c3](https://github.com/MustardSeedNetworks/stem/commit/05f29c3b71b2501ae174a5bb813a10c39a7e7d37))

## [0.24.128](https://github.com/MustardSeedNetworks/stem/compare/v0.24.127...v0.24.128) (2026-09-17)


### Bug Fixes

* **ci:** assert the release toolchain pins by shape, not by literal value ([#1324](https://github.com/MustardSeedNetworks/stem/issues/1324)) ([9d6f307](https://github.com/MustardSeedNetworks/stem/commit/9d6f30778b25dda3dd73a9f048074b8c1cb7393c))
* **deps:** update dependency valibot to v1.5.0 ([#1299](https://github.com/MustardSeedNetworks/stem/issues/1299)) ([cf240b4](https://github.com/MustardSeedNetworks/stem/commit/cf240b4fd9248aca61e574b44f0100efad070b62))
* **deps:** update frontend toolchain ([#1321](https://github.com/MustardSeedNetworks/stem/issues/1321)) ([56c670e](https://github.com/MustardSeedNetworks/stem/commit/56c670efe5f31e0d83e8a922c60c5e08f57d3598))


### Miscellaneous

* **deps:** lock file maintenance ([#1300](https://github.com/MustardSeedNetworks/stem/issues/1300)) ([f2bfe61](https://github.com/MustardSeedNetworks/stem/commit/f2bfe61f7416c698bca65b8ce088274ab90899b5))

## [0.24.127](https://github.com/MustardSeedNetworks/stem/compare/v0.24.126...v0.24.127) (2026-09-17)


### Bug Fixes

* **api:** require auth on the three license routes ([#1320](https://github.com/MustardSeedNetworks/stem/issues/1320)) ([b0ea2c0](https://github.com/MustardSeedNetworks/stem/commit/b0ea2c0d3c2f225c68eedc64d2b63282e53e7fe6)), closes [#1317](https://github.com/MustardSeedNetworks/stem/issues/1317)
* **ui:** drop the CSRF cache when a token refresh succeeds ([#1316](https://github.com/MustardSeedNetworks/stem/issues/1316)) ([06d3f8a](https://github.com/MustardSeedNetworks/stem/commit/06d3f8ab8c5976988e68f9ca26a0f8d9e40c1f74)), closes [#1315](https://github.com/MustardSeedNetworks/stem/issues/1315)

## [0.24.126](https://github.com/MustardSeedNetworks/stem/compare/v0.24.125...v0.24.126) (2026-09-17)


### Bug Fixes

* **deps:** update module github.com/go-webauthn/webauthn to v0.18.1 ([#1311](https://github.com/MustardSeedNetworks/stem/issues/1311)) ([5165afa](https://github.com/MustardSeedNetworks/stem/commit/5165afa84f6b36fa48cb0517d6fc2380f5ff0bfd))

## [0.24.125](https://github.com/MustardSeedNetworks/stem/compare/v0.24.124...v0.24.125) (2026-09-17)


### Documentation

* correct DEPLOYMENT, README and goreleaser claims the product rejects ([#1307](https://github.com/MustardSeedNetworks/stem/issues/1307)) ([127ac57](https://github.com/MustardSeedNetworks/stem/commit/127ac573d8a8a461047bf9bfd335a4eb64577897)), closes [#1254](https://github.com/MustardSeedNetworks/stem/issues/1254)

## [0.24.124](https://github.com/MustardSeedNetworks/stem/compare/v0.24.123...v0.24.124) (2026-09-17)


### Bug Fixes

* **ui:** translate the twelve literal aria-labels and the run-plan progress bar ([#1304](https://github.com/MustardSeedNetworks/stem/issues/1304)) ([c97aa17](https://github.com/MustardSeedNetworks/stem/commit/c97aa17fab1c6608035a95cd8c0c964eaeac4a28))


### Miscellaneous

* **theme:** adopt the corrected canonical msn-shared.css ([#1303](https://github.com/MustardSeedNetworks/stem/issues/1303)) ([e43b9d1](https://github.com/MustardSeedNetworks/stem/commit/e43b9d19cf66df41048f50f257b75fc6f26f571d)), closes [#1302](https://github.com/MustardSeedNetworks/stem/issues/1302)

## [0.24.123](https://github.com/MustardSeedNetworks/stem/compare/v0.24.122...v0.24.123) (2026-09-16)


### Bug Fixes

* **ui:** adopt the canonical fleet theme and hue set C ([#1297](https://github.com/MustardSeedNetworks/stem/issues/1297)) ([42c7783](https://github.com/MustardSeedNetworks/stem/commit/42c7783c1562733625c4d904c9aa16ce6ccc3b93)), closes [#1263](https://github.com/MustardSeedNetworks/stem/issues/1263)


### Miscellaneous

* **deps:** lock file maintenance ([#1294](https://github.com/MustardSeedNetworks/stem/issues/1294)) ([c78baa2](https://github.com/MustardSeedNetworks/stem/commit/c78baa2bb4d68bc70e6f0dd5b2ff909881031177))

## [0.24.122](https://github.com/MustardSeedNetworks/stem/compare/v0.24.121...v0.24.122) (2026-09-16)


### Bug Fixes

* **ui:** finish contextual help and keyboard tooltips ([#1290](https://github.com/MustardSeedNetworks/stem/issues/1290)) ([b1881b5](https://github.com/MustardSeedNetworks/stem/commit/b1881b5f427b24ca7a682bdfc0adeccf9e47e709))

## [0.24.121](https://github.com/MustardSeedNetworks/stem/compare/v0.24.120...v0.24.121) (2026-09-16)


### Miscellaneous

* **deps:** lock file maintenance ([#1289](https://github.com/MustardSeedNetworks/stem/issues/1289)) ([5bcd795](https://github.com/MustardSeedNetworks/stem/commit/5bcd795692374f3d87d56fd7ea726e71a6194ac2))
* **deps:** update node.js to v26.8.2 ([#1288](https://github.com/MustardSeedNetworks/stem/issues/1288)) ([dbdd175](https://github.com/MustardSeedNetworks/stem/commit/dbdd175f86c1a87d90fe2fa8fc7512abca470cd5))

## [0.24.120](https://github.com/MustardSeedNetworks/stem/compare/v0.24.119...v0.24.120) (2026-09-15)


### Bug Fixes

* **ui:** give every module page a first-visit empty state ([#1284](https://github.com/MustardSeedNetworks/stem/issues/1284)) ([86ec2ea](https://github.com/MustardSeedNetworks/stem/commit/86ec2ea12b20af894b811935b50d1a5338a5f349)), closes [#1257](https://github.com/MustardSeedNetworks/stem/issues/1257)


### Miscellaneous

* **deps:** lock file maintenance ([#1286](https://github.com/MustardSeedNetworks/stem/issues/1286)) ([a73d9b9](https://github.com/MustardSeedNetworks/stem/commit/a73d9b9d2c8e4e30182b6a5cd505b48c7c122848))

## [0.24.119](https://github.com/MustardSeedNetworks/stem/compare/v0.24.118...v0.24.119) (2026-09-15)


### Bug Fixes

* **deps:** update module golang.org/x/crypto to v0.57.0 ([#1274](https://github.com/MustardSeedNetworks/stem/issues/1274)) ([c39d066](https://github.com/MustardSeedNetworks/stem/commit/c39d0664bcc236c20ff86fba29c7fac023c3dcd6))
* **ui:** keep the result of a run that was stopped ([#1273](https://github.com/MustardSeedNetworks/stem/issues/1273)) ([60d5b3b](https://github.com/MustardSeedNetworks/stem/commit/60d5b3bf11104e9c2abc9f309f39ac1aabb4a5f2)), closes [#1248](https://github.com/MustardSeedNetworks/stem/issues/1248)


### Miscellaneous

* **deps:** lock file maintenance ([#1276](https://github.com/MustardSeedNetworks/stem/issues/1276)) ([781b8ea](https://github.com/MustardSeedNetworks/stem/commit/781b8ea7acd5c656b6943b78bc5b5710949d5af5))

## [0.24.118](https://github.com/MustardSeedNetworks/stem/compare/v0.24.117...v0.24.118) (2026-09-15)


### Bug Fixes

* **deploy:** stop a misconfigured install respinning, and stop claiming it worked ([#1270](https://github.com/MustardSeedNetworks/stem/issues/1270)) ([a68a793](https://github.com/MustardSeedNetworks/stem/commit/a68a793a594f9a34356ec29e3f5c234663f42242)), closes [#1249](https://github.com/MustardSeedNetworks/stem/issues/1249)


### Miscellaneous

* **deps:** lock file maintenance ([#1271](https://github.com/MustardSeedNetworks/stem/issues/1271)) ([2ff50ab](https://github.com/MustardSeedNetworks/stem/commit/2ff50ab541f8444f079e6628f4670c1052cff4d6))

## [0.24.117](https://github.com/MustardSeedNetworks/stem/compare/v0.24.116...v0.24.117) (2026-09-15)


### Bug Fixes

* **dataplane:** reject frames below the extended-format minimum instead of -22 ([#1266](https://github.com/MustardSeedNetworks/stem/issues/1266)) ([aa21d18](https://github.com/MustardSeedNetworks/stem/commit/aa21d18d4fba891aa925b2f34d170a3ff5f3d977))
* **ui:** route the License panel through the shared client ([#1256](https://github.com/MustardSeedNetworks/stem/issues/1256)) ([68f1b09](https://github.com/MustardSeedNetworks/stem/commit/68f1b09d3d844ed1408e24663027bb7f5298ec55)), closes [#1247](https://github.com/MustardSeedNetworks/stem/issues/1247)

## [0.24.116](https://github.com/MustardSeedNetworks/stem/compare/v0.24.115...v0.24.116) (2026-09-15)


### Bug Fixes

* **rfc2544:** report the measured throughput, not the offered rate ([#1241](https://github.com/MustardSeedNetworks/stem/issues/1241)) ([d084af2](https://github.com/MustardSeedNetworks/stem/commit/d084af2563aa689c8b8980531ec4f9d282c4a90f))

## [0.24.115](https://github.com/MustardSeedNetworks/stem/compare/v0.24.114...v0.24.115) (2026-09-15)


### Bug Fixes

* **dataplane:** fall back to AF_PACKET when AF_XDP cannot initialize ([#1238](https://github.com/MustardSeedNetworks/stem/issues/1238)) ([7185d6d](https://github.com/MustardSeedNetworks/stem/commit/7185d6da1c6fa504266231290233ff14528f743f))


### Miscellaneous

* **deps:** lock file maintenance ([#1236](https://github.com/MustardSeedNetworks/stem/issues/1236)) ([8ed6383](https://github.com/MustardSeedNetworks/stem/commit/8ed6383d6a02418c62b55eee5f32745cdcc6aed8))

## [0.24.114](https://github.com/MustardSeedNetworks/stem/compare/v0.24.113...v0.24.114) (2026-09-15)


### Documentation

* **adr:** ADR 0008 — record the CT307 double free and the decision to widen the gate ([#1229](https://github.com/MustardSeedNetworks/stem/issues/1229)) ([77645a4](https://github.com/MustardSeedNetworks/stem/commit/77645a44c52cb755b068451ca403fff9682309e1))
* **audits:** record the [#1217](https://github.com/MustardSeedNetworks/stem/issues/1217) wire proof and the three defects it found ([#1234](https://github.com/MustardSeedNetworks/stem/issues/1234)) ([dd7f359](https://github.com/MustardSeedNetworks/stem/commit/dd7f3592ff51ff1a5f0af6ede0fdba4ac821a105))

## [0.24.113](https://github.com/MustardSeedNetworks/stem/compare/v0.24.112...v0.24.113) (2026-09-15)


### Documentation

* **adr:** record the foundation move on 0006/0007/0009 and repair the index ([#1227](https://github.com/MustardSeedNetworks/stem/issues/1227)) ([c55cdb0](https://github.com/MustardSeedNetworks/stem/commit/c55cdb086c9814959841b7929b5ecfd69767ed5c)), closes [#1226](https://github.com/MustardSeedNetworks/stem/issues/1226)


### Miscellaneous

* **deps:** lock file maintenance ([#1187](https://github.com/MustardSeedNetworks/stem/issues/1187)) ([9826771](https://github.com/MustardSeedNetworks/stem/commit/9826771dee59497373f87ceaf48ba42ff6e26a38))
* **deps:** lock file maintenance ([#1225](https://github.com/MustardSeedNetworks/stem/issues/1225)) ([24e6936](https://github.com/MustardSeedNetworks/stem/commit/24e6936ca7764c0be4fa1554bb378ddc07545c46))

## [0.24.112](https://github.com/MustardSeedNetworks/stem/compare/v0.24.111...v0.24.112) (2026-09-15)


### Bug Fixes

* **rfc2544:** carry the throughput search bounds across the dataplane boundary ([#1221](https://github.com/MustardSeedNetworks/stem/issues/1221)) ([b5bc71d](https://github.com/MustardSeedNetworks/stem/commit/b5bc71d5dbfa17302bcbe854602cd904b2d26451))


### Miscellaneous

* **deps:** update module mvdan.cc/gofumpt to v0.12.0 ([#1222](https://github.com/MustardSeedNetworks/stem/issues/1222)) ([e8fd89d](https://github.com/MustardSeedNetworks/stem/commit/e8fd89df54440505515d7d010be9c7c8a13551a0))

## [0.24.111](https://github.com/MustardSeedNetworks/stem/compare/v0.24.110...v0.24.111) (2026-09-14)


### Documentation

* **audits:** diagnose [#1217](https://github.com/MustardSeedNetworks/stem/issues/1217) at the Go boundary and temper the dataplane claim ([#1219](https://github.com/MustardSeedNetworks/stem/issues/1219)) ([2bc431c](https://github.com/MustardSeedNetworks/stem/commit/2bc431ca3e01018dcdfc4322daad4c4d61fb0722))
* **audits:** record whether two Apple containers can stand in for the lab ([#1218](https://github.com/MustardSeedNetworks/stem/issues/1218)) ([54524a3](https://github.com/MustardSeedNetworks/stem/commit/54524a361afefabc6ae4920044a0ef56a61342a8))

## [0.24.110](https://github.com/MustardSeedNetworks/stem/compare/v0.24.109...v0.24.110) (2026-09-14)


### Documentation

* correct README and EDITIONS to the shipped product ([#1216](https://github.com/MustardSeedNetworks/stem/issues/1216)) ([8d26fc7](https://github.com/MustardSeedNetworks/stem/commit/8d26fc7bfa2a246c261a86f4db5391ae64adb46f))


### Continuous Integration

* **release:** arm the release PR only after two merged PRs ([#1213](https://github.com/MustardSeedNetworks/stem/issues/1213)) ([92ff68a](https://github.com/MustardSeedNetworks/stem/commit/92ff68a87b5d894f9eaee1247a0a371e9f1b80cb)), closes [#1212](https://github.com/MustardSeedNetworks/stem/issues/1212)

## [0.24.109](https://github.com/MustardSeedNetworks/stem/compare/v0.24.108...v0.24.109) (2026-09-14)


### Miscellaneous

* **deps:** update dependency @rolldown/plugin-babel to v0.2.4 ([#1209](https://github.com/MustardSeedNetworks/stem/issues/1209)) ([0292905](https://github.com/MustardSeedNetworks/stem/commit/0292905d1bae8233d0b0711130a17f4b75a89af0))

## [0.24.108](https://github.com/MustardSeedNetworks/stem/compare/v0.24.107...v0.24.108) (2026-09-13)


### Miscellaneous

* **deps:** update dependency lint-staged to v17.5.1 ([#1207](https://github.com/MustardSeedNetworks/stem/issues/1207)) ([5075a97](https://github.com/MustardSeedNetworks/stem/commit/5075a97516e9544d16da096ad7ae3ec21e644210))

## [0.24.107](https://github.com/MustardSeedNetworks/stem/compare/v0.24.106...v0.24.107) (2026-09-13)


### Tests

* **ui:** cover the result panel's failure surface ([#1204](https://github.com/MustardSeedNetworks/stem/issues/1204)) ([557db7a](https://github.com/MustardSeedNetworks/stem/commit/557db7a40c164ec5d12a50fc68a45bdbdd1db860))

## [0.24.106](https://github.com/MustardSeedNetworks/stem/compare/v0.24.105...v0.24.106) (2026-09-12)


### Bug Fixes

* **ci:** skip the reflect bench gate when no C changed ([#1199](https://github.com/MustardSeedNetworks/stem/issues/1199)) ([c6e21cf](https://github.com/MustardSeedNetworks/stem/commit/c6e21cf10231fca4f725cb40e0fc3b3d5fe3106b)), closes [#1198](https://github.com/MustardSeedNetworks/stem/issues/1198)

## [0.24.105](https://github.com/MustardSeedNetworks/stem/compare/v0.24.104...v0.24.105) (2026-09-12)


### Bug Fixes

* **api:** report the run ID for a run with no plan ([#1195](https://github.com/MustardSeedNetworks/stem/issues/1195)) ([3ceda65](https://github.com/MustardSeedNetworks/stem/commit/3ceda65ca90de5c0e288d360b17e3109a71027dd)), closes [#1193](https://github.com/MustardSeedNetworks/stem/issues/1193)


### Continuous Integration

* **ui:** enforce a coverage ratchet on the frontend suite ([#1194](https://github.com/MustardSeedNetworks/stem/issues/1194)) ([fe4f144](https://github.com/MustardSeedNetworks/stem/commit/fe4f1440dbfda3d3212dc27b4dda7874e310bfdc))

## [0.24.104](https://github.com/MustardSeedNetworks/stem/compare/v0.24.103...v0.24.104) (2026-09-12)


### Bug Fixes

* **reflector:** let the daemon actually start a reflector ([#1191](https://github.com/MustardSeedNetworks/stem/issues/1191)) ([5244505](https://github.com/MustardSeedNetworks/stem/commit/524450575bb488c5749ecec6f9e10fb9f9e213fc))

## [0.24.103](https://github.com/MustardSeedNetworks/stem/compare/v0.24.102...v0.24.103) (2026-09-12)


### Bug Fixes

* **auth:** stop a refresh token from authenticating API requests ([#1188](https://github.com/MustardSeedNetworks/stem/issues/1188)) ([cd77281](https://github.com/MustardSeedNetworks/stem/commit/cd772818e7bbaffc4073bf74d71e94ce860069a7)), closes [#1169](https://github.com/MustardSeedNetworks/stem/issues/1169)
* **daemonclient:** reload the descriptor when the daemon rejects a token ([#1189](https://github.com/MustardSeedNetworks/stem/issues/1189)) ([3745d4c](https://github.com/MustardSeedNetworks/stem/commit/3745d4cc221e1d391251ff3dceb6ff66d7fd3e55)), closes [#1179](https://github.com/MustardSeedNetworks/stem/issues/1179)

## [0.24.102](https://github.com/MustardSeedNetworks/stem/compare/v0.24.101...v0.24.102) (2026-09-11)


### Miscellaneous

* **deps:** lock file maintenance ([#1185](https://github.com/MustardSeedNetworks/stem/issues/1185)) ([8b6f635](https://github.com/MustardSeedNetworks/stem/commit/8b6f635a7f9cc43e0c559a031461345c6b1836f2))

## [0.24.101](https://github.com/MustardSeedNetworks/stem/compare/v0.24.100...v0.24.101) (2026-09-11)


### Miscellaneous

* **deps:** lock file maintenance ([#1183](https://github.com/MustardSeedNetworks/stem/issues/1183)) ([acb396c](https://github.com/MustardSeedNetworks/stem/commit/acb396ce3d7fe9a71209134f204c8ce5629520a7))

## [0.24.100](https://github.com/MustardSeedNetworks/stem/compare/v0.24.99...v0.24.100) (2026-09-11)


### Features

* **cli:** make `stem reflect` run in the daemon ([#1177](https://github.com/MustardSeedNetworks/stem/issues/1177)) ([57e7266](https://github.com/MustardSeedNetworks/stem/commit/57e726649982182bacff50f03a90674d53a93240)), closes [#1166](https://github.com/MustardSeedNetworks/stem/issues/1166)


### Miscellaneous

* **deps:** lock file maintenance ([#1180](https://github.com/MustardSeedNetworks/stem/issues/1180)) ([1d7423b](https://github.com/MustardSeedNetworks/stem/commit/1d7423b59f5136fec48c4a0bd2e3a311deec92d9))
* **deps:** update dependency undici to v8.10.2 ([#1178](https://github.com/MustardSeedNetworks/stem/issues/1178)) ([1e5cc85](https://github.com/MustardSeedNetworks/stem/commit/1e5cc853f6bcf200832750ce9acbb1a9def764ce))

## [0.24.99](https://github.com/MustardSeedNetworks/stem/compare/v0.24.98...v0.24.99) (2026-09-11)


### Bug Fixes

* **api:** make the run ID name exactly one run ([#1170](https://github.com/MustardSeedNetworks/stem/issues/1170)) ([d8cb644](https://github.com/MustardSeedNetworks/stem/commit/d8cb644f4edd81aeefa9fed551f24f1aea55cb38)), closes [#1166](https://github.com/MustardSeedNetworks/stem/issues/1166)

## [0.24.98](https://github.com/MustardSeedNetworks/stem/compare/v0.24.97...v0.24.98) (2026-09-11)


### Miscellaneous

* **deps:** lock file maintenance ([#1172](https://github.com/MustardSeedNetworks/stem/issues/1172)) ([e6eba27](https://github.com/MustardSeedNetworks/stem/commit/e6eba270e113a18222b3c33b3e7d200e09a96a69))

## [0.24.97](https://github.com/MustardSeedNetworks/stem/compare/v0.24.96...v0.24.97) (2026-09-10)


### Features

* **auth:** publish a local CLI credential from the daemon ([#1168](https://github.com/MustardSeedNetworks/stem/issues/1168)) ([ab84ed1](https://github.com/MustardSeedNetworks/stem/commit/ab84ed1bdf48f051535a3535f12fca4508c3a9ca)), closes [#1166](https://github.com/MustardSeedNetworks/stem/issues/1166)

## [0.24.96](https://github.com/MustardSeedNetworks/stem/compare/v0.24.95...v0.24.96) (2026-09-10)


### Bug Fixes

* keep CLI help aligned with runtime flags ([#1164](https://github.com/MustardSeedNetworks/stem/issues/1164)) ([b6b5977](https://github.com/MustardSeedNetworks/stem/commit/b6b597796624839fa97cdcb79fdd6df5ea9ba8b4))

## [0.24.95](https://github.com/MustardSeedNetworks/stem/compare/v0.24.94...v0.24.95) (2026-09-10)


### Documentation

* remove obsolete seedtest man pages ([#1163](https://github.com/MustardSeedNetworks/stem/issues/1163)) ([a12facf](https://github.com/MustardSeedNetworks/stem/commit/a12facf4332c16523ed890c9435196ed50618105))

## [0.24.94](https://github.com/MustardSeedNetworks/stem/compare/v0.24.93...v0.24.94) (2026-09-10)


### Bug Fixes

* **deps:** update dependency i18next to v26.4.2 ([#1161](https://github.com/MustardSeedNetworks/stem/issues/1161)) ([2ed6f4a](https://github.com/MustardSeedNetworks/stem/commit/2ed6f4a5f25582963e49c39c9682c189b5be27e2))
* stabilize performance benchmark layout ([#1160](https://github.com/MustardSeedNetworks/stem/issues/1160)) ([55680d5](https://github.com/MustardSeedNetworks/stem/commit/55680d5f4a97d056334e2bc24ad4c21f671290b4))

## [0.24.93](https://github.com/MustardSeedNetworks/stem/compare/v0.24.92...v0.24.93) (2026-09-10)


### Bug Fixes

* raise auth limit for e2e ([#1157](https://github.com/MustardSeedNetworks/stem/issues/1157)) ([0958310](https://github.com/MustardSeedNetworks/stem/commit/0958310780614d41c9645630281965d2a4c32659))

## [0.24.92](https://github.com/MustardSeedNetworks/stem/compare/v0.24.91...v0.24.92) (2026-09-10)


### Bug Fixes

* report effective license tier ([#1153](https://github.com/MustardSeedNetworks/stem/issues/1153)) ([2402339](https://github.com/MustardSeedNetworks/stem/commit/2402339ed2d39701cf849bfe0e67922c741d83a6))

## [0.24.91](https://github.com/MustardSeedNetworks/stem/compare/v0.24.90...v0.24.91) (2026-09-10)


### Performance Improvements

* split optional interface bundles ([#1150](https://github.com/MustardSeedNetworks/stem/issues/1150)) ([a112897](https://github.com/MustardSeedNetworks/stem/commit/a112897412476493c99003a4541d297ec35e01b6))

## [0.24.90](https://github.com/MustardSeedNetworks/stem/compare/v0.24.89...v0.24.90) (2026-09-10)


### Bug Fixes

* honor test parameters and configure reflector peers ([#1148](https://github.com/MustardSeedNetworks/stem/issues/1148)) ([e37114b](https://github.com/MustardSeedNetworks/stem/commit/e37114bdde402b77f7bf025a2710a7888a50f4e3))

## [0.24.89](https://github.com/MustardSeedNetworks/stem/compare/v0.24.88...v0.24.89) (2026-09-10)


### Bug Fixes

* surface test result failures ([#1143](https://github.com/MustardSeedNetworks/stem/issues/1143)) ([dc262a9](https://github.com/MustardSeedNetworks/stem/commit/dc262a927e3e77f8b3706a6f4e00d69ad24039ff))

## [0.24.88](https://github.com/MustardSeedNetworks/stem/compare/v0.24.87...v0.24.88) (2026-09-10)


### Bug Fixes

* **ui:** make stop a request with an outcome, and send CSRF from authFetch ([#1141](https://github.com/MustardSeedNetworks/stem/issues/1141)) ([7c2b9fa](https://github.com/MustardSeedNetworks/stem/commit/7c2b9fadd54dd3b1946e23b6ce199eab1d63e965))

## [0.24.87](https://github.com/MustardSeedNetworks/stem/compare/v0.24.86...v0.24.87) (2026-09-10)


### Features

* **api:** server-owned run plan with per-step progress ([#1138](https://github.com/MustardSeedNetworks/stem/issues/1138)) ([ddfc9a3](https://github.com/MustardSeedNetworks/stem/commit/ddfc9a34e93c2291367b9554514e8ba7f3b1a3b1))

## [0.24.86](https://github.com/MustardSeedNetworks/stem/compare/v0.24.85...v0.24.86) (2026-09-09)


### Bug Fixes

* **ui:** say that run history is per-browser and capped ([#1133](https://github.com/MustardSeedNetworks/stem/issues/1133)) ([12710a6](https://github.com/MustardSeedNetworks/stem/commit/12710a6030313accef53e03ad8516bfa953b956a))


### Miscellaneous

* **deps:** lock file maintenance ([#1132](https://github.com/MustardSeedNetworks/stem/issues/1132)) ([369526d](https://github.com/MustardSeedNetworks/stem/commit/369526d65f2e03745584cf28e7f2703f729d3fd6))

## [0.24.85](https://github.com/MustardSeedNetworks/stem/compare/v0.24.84...v0.24.85) (2026-09-09)


### Code Refactoring

* **trafficgen:** extract config building and raise coverage from 61% to 81% ([#1131](https://github.com/MustardSeedNetworks/stem/issues/1131)) ([1f44e1c](https://github.com/MustardSeedNetworks/stem/commit/1f44e1c4c5ad901782b8919c300a267c25464334))

## [0.24.84](https://github.com/MustardSeedNetworks/stem/compare/v0.24.83...v0.24.84) (2026-09-09)


### Bug Fixes

* support RFC 2544 minimum frames ([#1119](https://github.com/MustardSeedNetworks/stem/issues/1119)) ([cb2aa68](https://github.com/MustardSeedNetworks/stem/commit/cb2aa683a6d3ffb78a2a6556ea606f5d8ecc15ea))


### Continuous Integration

* gate unread request fields ([#1122](https://github.com/MustardSeedNetworks/stem/issues/1122)) ([33bef38](https://github.com/MustardSeedNetworks/stem/commit/33bef38018b15f3c075715e3995c4e07a430b837))


### Miscellaneous

* **deps:** lock file maintenance ([#1121](https://github.com/MustardSeedNetworks/stem/issues/1121)) ([4a37fe7](https://github.com/MustardSeedNetworks/stem/commit/4a37fe7e757d515b628aadb0b25308826a05b781))

## [0.24.83](https://github.com/MustardSeedNetworks/stem/compare/v0.24.82...v0.24.83) (2026-09-09)


### Miscellaneous

* **deps:** lock file maintenance ([#1118](https://github.com/MustardSeedNetworks/stem/issues/1118)) ([0ec9e84](https://github.com/MustardSeedNetworks/stem/commit/0ec9e8429aea49e083729306468a95fd3f5df707))

## [0.24.82](https://github.com/MustardSeedNetworks/stem/compare/v0.24.81...v0.24.82) (2026-09-09)


### Bug Fixes

* initialize RFC 2544 latency dataplane ([#1110](https://github.com/MustardSeedNetworks/stem/issues/1110)) ([3621998](https://github.com/MustardSeedNetworks/stem/commit/3621998d1a94e7dfa95c5dd26589f17370dccecf))


### Miscellaneous

* **deps:** lock file maintenance ([#1113](https://github.com/MustardSeedNetworks/stem/issues/1113)) ([f3b6b3a](https://github.com/MustardSeedNetworks/stem/commit/f3b6b3a3f4a9586b211ba9e89a1f906097105c41))
* **deps:** update dependency @chromatic-com/storybook to v5.3.1 ([#1111](https://github.com/MustardSeedNetworks/stem/issues/1111)) ([56e9565](https://github.com/MustardSeedNetworks/stem/commit/56e95653b50a2887bd752920f01dbb0fd3dbcb1d))
* **deps:** update storybook monorepo to v10.6.0 ([#1112](https://github.com/MustardSeedNetworks/stem/issues/1112)) ([80d492b](https://github.com/MustardSeedNetworks/stem/commit/80d492bcbf5434bd1dccd315d0a810744ea40aac))

## [0.24.81](https://github.com/MustardSeedNetworks/stem/compare/v0.24.80...v0.24.81) (2026-09-09)


### Tests

* **database:** raise internal/database coverage from 29% to 89% ([#1108](https://github.com/MustardSeedNetworks/stem/issues/1108)) ([365fbb4](https://github.com/MustardSeedNetworks/stem/commit/365fbb4a61acf48c3e7c40005241a2f91fcfbe42))

## [0.24.80](https://github.com/MustardSeedNetworks/stem/compare/v0.24.79...v0.24.80) (2026-09-09)


### Tests

* **truststore:** cover the anchor-path guard, trimError and the platform guards ([#1104](https://github.com/MustardSeedNetworks/stem/issues/1104)) ([08efad7](https://github.com/MustardSeedNetworks/stem/commit/08efad7fd5c7fc822cc4a0242d19a51d5b820108))

## [0.24.79](https://github.com/MustardSeedNetworks/stem/compare/v0.24.78...v0.24.79) (2026-09-09)


### Tests

* **cmd:** cover cmd/stem behaviour, replacing a self-referential fixture ([#1099](https://github.com/MustardSeedNetworks/stem/issues/1099)) ([754efdf](https://github.com/MustardSeedNetworks/stem/commit/754efdf479d38aba8bf1105e1910b9123aba63d3))

## [0.24.78](https://github.com/MustardSeedNetworks/stem/compare/v0.24.77...v0.24.78) (2026-09-09)


### Bug Fixes

* **api:** default test type to a registered standard and render the 402 ([#1094](https://github.com/MustardSeedNetworks/stem/issues/1094)) ([6946629](https://github.com/MustardSeedNetworks/stem/commit/6946629f0127a4ec0b90e02db58815709dd38d5c))

## [0.24.77](https://github.com/MustardSeedNetworks/stem/compare/v0.24.76...v0.24.77) (2026-09-08)


### Miscellaneous

* **deps:** lock file maintenance ([#1090](https://github.com/MustardSeedNetworks/stem/issues/1090)) ([9502e9d](https://github.com/MustardSeedNetworks/stem/commit/9502e9ddc4cb5eb398c5d211747e60b53a26f2da))

## [0.24.76](https://github.com/MustardSeedNetworks/stem/compare/v0.24.75...v0.24.76) (2026-09-08)


### Miscellaneous

* **deps:** lock file maintenance ([#1085](https://github.com/MustardSeedNetworks/stem/issues/1085)) ([c525950](https://github.com/MustardSeedNetworks/stem/commit/c525950f84348ca04905bb741799ea4212b09b7b))

## [0.24.75](https://github.com/MustardSeedNetworks/stem/compare/v0.24.74...v0.24.75) (2026-09-08)


### Bug Fixes

* **license:** fail closed to Free when the licence is unusable ([#1076](https://github.com/MustardSeedNetworks/stem/issues/1076)) ([c4cc176](https://github.com/MustardSeedNetworks/stem/commit/c4cc176117e4142e239ab24a51e166d2cfa305b3)), closes [#1068](https://github.com/MustardSeedNetworks/stem/issues/1068)


### Miscellaneous

* **deps:** update dependency json-schema-to-typescript to v16 ([#986](https://github.com/MustardSeedNetworks/stem/issues/986)) ([15ff3f1](https://github.com/MustardSeedNetworks/stem/commit/15ff3f19a11b3521d8228eb5b1d5bcc74e4b5f55))

## [0.24.74](https://github.com/MustardSeedNetworks/stem/compare/v0.24.73...v0.24.74) (2026-09-08)


### Bug Fixes

* **deps:** update go dependencies ([#1074](https://github.com/MustardSeedNetworks/stem/issues/1074)) ([3b56250](https://github.com/MustardSeedNetworks/stem/commit/3b562503b6b6f80a64db71bfb74d87834432695e))

## [0.24.73](https://github.com/MustardSeedNetworks/stem/compare/v0.24.72...v0.24.73) (2026-09-08)


### Features

* **license:** enforce the Pro feature catalog at the API ([#1071](https://github.com/MustardSeedNetworks/stem/issues/1071)) ([17bf1c3](https://github.com/MustardSeedNetworks/stem/commit/17bf1c36db799bb56bad66ed7ccabbe88c3c37d8))


### Miscellaneous

* **deps:** update dependency lint-staged to v17.5.0 ([#1072](https://github.com/MustardSeedNetworks/stem/issues/1072)) ([98ae25c](https://github.com/MustardSeedNetworks/stem/commit/98ae25cfe1af8d259a299aae65b46cab0f2be329))

## [0.24.72](https://github.com/MustardSeedNetworks/stem/compare/v0.24.71...v0.24.72) (2026-09-08)


### Features

* **api:** trusted-proxy CIDRs for X-Forwarded-For ([#1064](https://github.com/MustardSeedNetworks/stem/issues/1064)) ([6c510fc](https://github.com/MustardSeedNetworks/stem/commit/6c510fc58becbee9a55a4c307fb441c124dc1e12)), closes [#962](https://github.com/MustardSeedNetworks/stem/issues/962)

## [0.24.71](https://github.com/MustardSeedNetworks/stem/compare/v0.24.70...v0.24.71) (2026-09-08)


### Bug Fixes

* **e2e:** run the suite against the daemon, not the dev server ([#1062](https://github.com/MustardSeedNetworks/stem/issues/1062)) ([972861e](https://github.com/MustardSeedNetworks/stem/commit/972861e9b001dec77fbaa6ce0f3452f2efa5a073)), closes [#959](https://github.com/MustardSeedNetworks/stem/issues/959)

## [0.24.70](https://github.com/MustardSeedNetworks/stem/compare/v0.24.69...v0.24.70) (2026-09-08)


### Miscellaneous

* **deps:** lock file maintenance ([#1058](https://github.com/MustardSeedNetworks/stem/issues/1058)) ([6344c49](https://github.com/MustardSeedNetworks/stem/commit/6344c49fda2212ed86deed5a229cbde12fe1e029))
* **deps:** update mustardseednetworks/.github action to v1.12.0 ([#1057](https://github.com/MustardSeedNetworks/stem/issues/1057)) ([929de9c](https://github.com/MustardSeedNetworks/stem/commit/929de9c000f34f5c3acca5784a7605654be9c38f))

## [0.24.69](https://github.com/MustardSeedNetworks/stem/compare/v0.24.68...v0.24.69) (2026-09-07)


### Miscellaneous

* **deps:** bump foundation to v0.5.5, validator to v10.30.4, lucide-react to 1.38.0 ([#1053](https://github.com/MustardSeedNetworks/stem/issues/1053)) ([d08af63](https://github.com/MustardSeedNetworks/stem/commit/d08af63410ca0a9547c136c0ebeb54990c5be1bf))

## [0.24.68](https://github.com/MustardSeedNetworks/stem/compare/v0.24.67...v0.24.68) (2026-09-07)


### Miscellaneous

* **deps:** lock file maintenance ([#1054](https://github.com/MustardSeedNetworks/stem/issues/1054)) ([92f3ba1](https://github.com/MustardSeedNetworks/stem/commit/92f3ba127452fc2c2ae9b7a31ae249bf4b5553f3))

## [0.24.67](https://github.com/MustardSeedNetworks/stem/compare/v0.24.66...v0.24.67) (2026-09-07)


### Documentation

* archive the two stale audit snapshots under docs/audits/ with an index ([#1050](https://github.com/MustardSeedNetworks/stem/issues/1050)) ([9442cb0](https://github.com/MustardSeedNetworks/stem/commit/9442cb0790383deea7576230fdd2c96f04a85578))

## [0.24.66](https://github.com/MustardSeedNetworks/stem/compare/v0.24.65...v0.24.66) (2026-09-07)


### Miscellaneous

* **deps:** lock file maintenance ([#1046](https://github.com/MustardSeedNetworks/stem/issues/1046)) ([4fd3f98](https://github.com/MustardSeedNetworks/stem/commit/4fd3f98dce0f951db7d453fdbd3ddcdb6ff67f9e))

## [0.24.65](https://github.com/MustardSeedNetworks/stem/compare/v0.24.64...v0.24.65) (2026-09-07)


### Documentation

* delete the stale distribution roadmap and fix the install command ([#1044](https://github.com/MustardSeedNetworks/stem/issues/1044)) ([70038c3](https://github.com/MustardSeedNetworks/stem/commit/70038c30b54f83411ea32d0ce5d5ec00fd91484b)), closes [#1043](https://github.com/MustardSeedNetworks/stem/issues/1043)

## [0.24.64](https://github.com/MustardSeedNetworks/stem/compare/v0.24.63...v0.24.64) (2026-09-07)


### Bug Fixes

* retire the Enterprise tier and the old key format from every customer-facing surface ([#1038](https://github.com/MustardSeedNetworks/stem/issues/1038)) ([efb0d97](https://github.com/MustardSeedNetworks/stem/commit/efb0d97aaac64011c433b3aa4fe5abb1560ac589))


### Miscellaneous

* **deps:** lock file maintenance ([#1041](https://github.com/MustardSeedNetworks/stem/issues/1041)) ([7b52b99](https://github.com/MustardSeedNetworks/stem/commit/7b52b990c206864211ce9a8723571beb3ed752f9))

## [0.24.63](https://github.com/MustardSeedNetworks/stem/compare/v0.24.62...v0.24.63) (2026-09-07)


### Miscellaneous

* **deps:** lock file maintenance ([#1034](https://github.com/MustardSeedNetworks/stem/issues/1034)) ([3db8c05](https://github.com/MustardSeedNetworks/stem/commit/3db8c05106034d6acc3534cc9054bbd81034fc88))

## [0.24.62](https://github.com/MustardSeedNetworks/stem/compare/v0.24.61...v0.24.62) (2026-09-07)


### Miscellaneous

* **deps:** update mustardseednetworks/.github action to v1.11.0 ([#1031](https://github.com/MustardSeedNetworks/stem/issues/1031)) ([03ab90f](https://github.com/MustardSeedNetworks/stem/commit/03ab90f500198de97d1e85439251998c49d79100))

## [0.24.61](https://github.com/MustardSeedNetworks/stem/compare/v0.24.60...v0.24.61) (2026-09-06)


### Miscellaneous

* **deps:** lock file maintenance ([#1029](https://github.com/MustardSeedNetworks/stem/issues/1029)) ([f10271e](https://github.com/MustardSeedNetworks/stem/commit/f10271e0a1daa6d24400ff97d7a6890d61491f2f))

## [0.24.60](https://github.com/MustardSeedNetworks/stem/compare/v0.24.59...v0.24.60) (2026-09-06)


### Continuous Integration

* install the pinned golangci-lint when the local version differs ([#1026](https://github.com/MustardSeedNetworks/stem/issues/1026)) ([6377d59](https://github.com/MustardSeedNetworks/stem/commit/6377d590fbe3e25c630901c3a9eca3827b8476dd))

## [0.24.59](https://github.com/MustardSeedNetworks/stem/compare/v0.24.58...v0.24.59) (2026-09-06)


### Bug Fixes

* **deps:** update dependency react-hook-form to v7.87.0 ([#1023](https://github.com/MustardSeedNetworks/stem/issues/1023)) ([bf4cfdb](https://github.com/MustardSeedNetworks/stem/commit/bf4cfdb4a5a8bfcbce232d177904770a113c7835))

## [0.24.58](https://github.com/MustardSeedNetworks/stem/compare/v0.24.57...v0.24.58) (2026-09-06)


### Miscellaneous

* **deps:** update pre-commit hook gitleaks/gitleaks to v8.30.1 ([#1018](https://github.com/MustardSeedNetworks/stem/issues/1018)) ([df60e4e](https://github.com/MustardSeedNetworks/stem/commit/df60e4e13283743140f547cc48dcff22b05c6f1e))
* **deps:** update pre-commit hook igorshubovych/markdownlint-cli to v0.49.1 ([#1019](https://github.com/MustardSeedNetworks/stem/issues/1019)) ([a3c2dae](https://github.com/MustardSeedNetworks/stem/commit/a3c2daecffc5b09b4ee05ede22cae93f29a30f6a))
* **deps:** update pre-commit hook koalaman/shellcheck-precommit to v0.11.0 ([#1020](https://github.com/MustardSeedNetworks/stem/issues/1020)) ([4fd8e45](https://github.com/MustardSeedNetworks/stem/commit/4fd8e453da257086befdd13bc22206b826b2a467))

## [0.24.57](https://github.com/MustardSeedNetworks/stem/compare/v0.24.56...v0.24.57) (2026-09-05)


### Miscellaneous

* **deps:** lock file maintenance ([#1016](https://github.com/MustardSeedNetworks/stem/issues/1016)) ([2f4092c](https://github.com/MustardSeedNetworks/stem/commit/2f4092cd4f88dbb5b329acb3bc675f68414729e1))

## [0.24.56](https://github.com/MustardSeedNetworks/stem/compare/v0.24.55...v0.24.56) (2026-09-05)


### Miscellaneous

* **deps:** update dependency fast-uri to v4.1.4 ([#1013](https://github.com/MustardSeedNetworks/stem/issues/1013)) ([9bfd30f](https://github.com/MustardSeedNetworks/stem/commit/9bfd30fd26287fb6d3b49b458b2211e2bb17a2e8))

## [0.24.55](https://github.com/MustardSeedNetworks/stem/compare/v0.24.54...v0.24.55) (2026-09-05)


### Continuous Integration

* give release-please's gh calls a repository ([#1009](https://github.com/MustardSeedNetworks/stem/issues/1009)) ([8263fa4](https://github.com/MustardSeedNetworks/stem/commit/8263fa41fb2a345c5bee6b2b2dd95e2ddb342b3d)), closes [#1008](https://github.com/MustardSeedNetworks/stem/issues/1008)

## [0.24.54](https://github.com/MustardSeedNetworks/stem/compare/v0.24.53...v0.24.54) (2026-09-05)


### Bug Fixes

* **deps:** update dependency react-router to v8.3.1 ([#993](https://github.com/MustardSeedNetworks/stem/issues/993)) ([f8bef6b](https://github.com/MustardSeedNetworks/stem/commit/f8bef6becbe825541d9214270e8cd71099eeda2c))


### Documentation

* clear the markdown debt that fails the docs gate on any touched file ([#989](https://github.com/MustardSeedNetworks/stem/issues/989)) ([dd33593](https://github.com/MustardSeedNetworks/stem/commit/dd33593479f85fac22a284e7b26dc5805913eac4)), closes [#988](https://github.com/MustardSeedNetworks/stem/issues/988)


### Continuous Integration

* arm auto-merge on the release PR ([#996](https://github.com/MustardSeedNetworks/stem/issues/996)) ([008f27f](https://github.com/MustardSeedNetworks/stem/commit/008f27faac166a4d8e43633ba7571997d1b6e624)), closes [#995](https://github.com/MustardSeedNetworks/stem/issues/995)
* collapse the file-size gate to one enforced limit ([#998](https://github.com/MustardSeedNetworks/stem/issues/998)) ([626d8b2](https://github.com/MustardSeedNetworks/stem/commit/626d8b2dec54391e17fc3878c4cf4b865e80cb87)), closes [#997](https://github.com/MustardSeedNetworks/stem/issues/997)
* exclude both G204 wordings from the gosec gate, matching seed ([#1000](https://github.com/MustardSeedNetworks/stem/issues/1000)) ([b313f27](https://github.com/MustardSeedNetworks/stem/commit/b313f27b93620d4ff21b63b2e52ef4a34f259bf8))
* give the E2E build full history so git describe can reach a tag ([#1006](https://github.com/MustardSeedNetworks/stem/issues/1006)) ([968e1d7](https://github.com/MustardSeedNetworks/stem/commit/968e1d79eb947be8f9632149eb6941ba8be9822d)), closes [#1005](https://github.com/MustardSeedNetworks/stem/issues/1005)
* inject the version ldflags into the E2E build ([#991](https://github.com/MustardSeedNetworks/stem/issues/991)) ([21cb621](https://github.com/MustardSeedNetworks/stem/commit/21cb621646666935f3ecdfa4bd7944d3166b91f4))
* lint the Windows tree with GOOS=windows, gating new findings only ([#1003](https://github.com/MustardSeedNetworks/stem/issues/1003)) ([4a625e9](https://github.com/MustardSeedNetworks/stem/commit/4a625e9b2b5c44eca65b9114e8807a1e45729a26)), closes [#1001](https://github.com/MustardSeedNetworks/stem/issues/1001)
* tell a registry outage apart from a vulnerability in npm audit ([#1004](https://github.com/MustardSeedNetworks/stem/issues/1004)) ([108102e](https://github.com/MustardSeedNetworks/stem/commit/108102e0856180cc9605e6e7bb624e4975e0f903)), closes [#1002](https://github.com/MustardSeedNetworks/stem/issues/1002)


### Miscellaneous

* **deps:** lock file maintenance ([#1007](https://github.com/MustardSeedNetworks/stem/issues/1007)) ([b5448be](https://github.com/MustardSeedNetworks/stem/commit/b5448be2d89ba9a439b05b153454a3376758d411))
* **deps:** lock file maintenance ([#987](https://github.com/MustardSeedNetworks/stem/issues/987)) ([b281a61](https://github.com/MustardSeedNetworks/stem/commit/b281a61252590210a9df190b3c8fb461104b607b))
* **deps:** lock file maintenance ([#994](https://github.com/MustardSeedNetworks/stem/issues/994)) ([182134e](https://github.com/MustardSeedNetworks/stem/commit/182134e364b0f8980172efcc05dea98548d2ae96))

## [0.24.53](https://github.com/MustardSeedNetworks/stem/compare/v0.24.52...v0.24.53) (2026-09-04)


### Documentation

* **ci:** correct the golangci-lint version CI.md tells you to run ([#984](https://github.com/MustardSeedNetworks/stem/issues/984)) ([eaa8149](https://github.com/MustardSeedNetworks/stem/commit/eaa8149b59655b08bc03c0ae46481608e83a9eaf)), closes [#983](https://github.com/MustardSeedNetworks/stem/issues/983)


### Continuous Integration

* give each main commit its own concurrency group ([#979](https://github.com/MustardSeedNetworks/stem/issues/979)) ([cdf9ee4](https://github.com/MustardSeedNetworks/stem/commit/cdf9ee4070f7a8a369700e199ab64d6e5bab8ee5)), closes [#978](https://github.com/MustardSeedNetworks/stem/issues/978)


### Miscellaneous

* **deps:** lock file maintenance ([#975](https://github.com/MustardSeedNetworks/stem/issues/975)) ([d8564eb](https://github.com/MustardSeedNetworks/stem/commit/d8564ebf1a3b0e2c881366186280d9b186d18894))
* **deps:** lock file maintenance ([#977](https://github.com/MustardSeedNetworks/stem/issues/977)) ([af66269](https://github.com/MustardSeedNetworks/stem/commit/af66269176a36c89bbf74d8bfdf41fdbc9aff1a7))
* **deps:** lock file maintenance ([#980](https://github.com/MustardSeedNetworks/stem/issues/980)) ([6602a99](https://github.com/MustardSeedNetworks/stem/commit/6602a99b3246c79f651bdcc46fde8d4560f7d7a6))
* **deps:** update dependency @vitejs/plugin-react to v6.1.1 ([#985](https://github.com/MustardSeedNetworks/stem/issues/985)) ([070ed0a](https://github.com/MustardSeedNetworks/stem/commit/070ed0ab4debcee6964dd54beda59c8c5b70a3ec))
* refresh Go dependencies to latest ([#974](https://github.com/MustardSeedNetworks/stem/issues/974)) ([3a48b8b](https://github.com/MustardSeedNetworks/stem/commit/3a48b8bebd3a0bd0ff112b782cd8996771c29afe)), closes [#973](https://github.com/MustardSeedNetworks/stem/issues/973)

## [0.24.52](https://github.com/MustardSeedNetworks/stem/compare/v0.24.51...v0.24.52) (2026-09-02)


### Bug Fixes

* **ci:** let the check gates see files that are not staged yet ([#956](https://github.com/MustardSeedNetworks/stem/issues/956)) ([035bc1a](https://github.com/MustardSeedNetworks/stem/commit/035bc1ad0483fcbb127bf6a8a1ad3566ef75ced7)), closes [#951](https://github.com/MustardSeedNetworks/stem/issues/951)

## [0.24.51](https://github.com/MustardSeedNetworks/stem/compare/v0.24.50...v0.24.51) (2026-09-02)


### Bug Fixes

* **ci:** pre-bundle the deps storybook discovers mid-run ([#969](https://github.com/MustardSeedNetworks/stem/issues/969)) ([ec79839](https://github.com/MustardSeedNetworks/stem/commit/ec79839f86ed10bd318fdfb483e75d32ab45cbe8)), closes [#955](https://github.com/MustardSeedNetworks/stem/issues/955)


### Code Refactoring

* **dataplane:** remove the DPDK backend that was never compiled ([#963](https://github.com/MustardSeedNetworks/stem/issues/963)) ([cf571f5](https://github.com/MustardSeedNetworks/stem/commit/cf571f5e99cd5284ee86b787f3e42c27ba2a39b7))

## [0.24.50](https://github.com/MustardSeedNetworks/stem/compare/v0.24.49...v0.24.50) (2026-09-02)


### Bug Fixes

* **ui:** converge mfaApi's CSRF handling onto lib/csrf ([#957](https://github.com/MustardSeedNetworks/stem/issues/957)) ([6b0e9ac](https://github.com/MustardSeedNetworks/stem/commit/6b0e9ac3a9d7a70fd23b710da497851aeb929fee))


### Miscellaneous

* **e2e:** scope the ambiguous locators instead of picking an index ([#960](https://github.com/MustardSeedNetworks/stem/issues/960)) ([5b99275](https://github.com/MustardSeedNetworks/stem/commit/5b99275799bc0c5e389a6f85c20567b4dfb09327))
* **ui:** split the result tables out of ModuleCard ([#958](https://github.com/MustardSeedNetworks/stem/issues/958)) ([bb7e5b5](https://github.com/MustardSeedNetworks/stem/commit/bb7e5b595958b8fb258d34bee7bc05e6770d7ef5)), closes [#946](https://github.com/MustardSeedNetworks/stem/issues/946)

## [0.24.49](https://github.com/MustardSeedNetworks/stem/compare/v0.24.48...v0.24.49) (2026-09-02)


### Features

* **api:** enforce the DTO validation rules that were never run ([#942](https://github.com/MustardSeedNetworks/stem/issues/942)) ([6e3c385](https://github.com/MustardSeedNetworks/stem/commit/6e3c3858c620534c8af9c5aafbc4590d43833f0b)), closes [#268](https://github.com/MustardSeedNetworks/stem/issues/268)


### Bug Fixes

* **a11y:** make the Storybook accessibility gate blocking ([#939](https://github.com/MustardSeedNetworks/stem/issues/939)) ([e4c8a5e](https://github.com/MustardSeedNetworks/stem/commit/e4c8a5e1ac58a51ff92ebcb5b808a5a6660c945e))
* **auth:** key failed-login tracking on the peer, not a spoofable header ([#938](https://github.com/MustardSeedNetworks/stem/issues/938)) ([f94faa7](https://github.com/MustardSeedNetworks/stem/commit/f94faa74fddd46c63d30b11c1bb07464b133fd83)), closes [#807](https://github.com/MustardSeedNetworks/stem/issues/807)
* **build:** let the C lint step build its own compile database ([#936](https://github.com/MustardSeedNetworks/stem/issues/936)) ([9e569e3](https://github.com/MustardSeedNetworks/stem/commit/9e569e3d3319a1ac5fe8581ead2e8cf917a60525)), closes [#655](https://github.com/MustardSeedNetworks/stem/issues/655)
* **ci:** make the TODO tracker report real TODOs ([#933](https://github.com/MustardSeedNetworks/stem/issues/933)) ([339cb9f](https://github.com/MustardSeedNetworks/stem/commit/339cb9f588fbf8b7105bbe34ad4c4b9773a5de77))
* **ci:** retry the playwright browser download ([#932](https://github.com/MustardSeedNetworks/stem/issues/932)) ([fa03a7c](https://github.com/MustardSeedNetworks/stem/commit/fa03a7c4a24e0ba41ef4652ab996af5e595c7886)), closes [#661](https://github.com/MustardSeedNetworks/stem/issues/661)
* **i18n:** translate the reflector page copy the detector cannot see ([#937](https://github.com/MustardSeedNetworks/stem/issues/937)) ([1fdf108](https://github.com/MustardSeedNetworks/stem/commit/1fdf10836c167f2f845f3b53cdfb34aeb302b517)), closes [#779](https://github.com/MustardSeedNetworks/stem/issues/779)
* **ui:** send the CSRF token when switching role ([#952](https://github.com/MustardSeedNetworks/stem/issues/952)) ([321939d](https://github.com/MustardSeedNetworks/stem/commit/321939d35e034ff7869404eb833bc5bcc46e66cc)), closes [#638](https://github.com/MustardSeedNetworks/stem/issues/638)


### Code Refactoring

* **auth:** delete the unused role-aware user store ([#934](https://github.com/MustardSeedNetworks/stem/issues/934)) ([9976795](https://github.com/MustardSeedNetworks/stem/commit/9976795b9a74f9e71099ee4408e243b367881a8f)), closes [#344](https://github.com/MustardSeedNetworks/stem/issues/344)


### Documentation

* **performance:** document the end-to-end testing workflows Stem supports ([#945](https://github.com/MustardSeedNetworks/stem/issues/945)) ([84e3591](https://github.com/MustardSeedNetworks/stem/commit/84e3591ef5017cca91ad3128c79a2cd4b16a7fc0))


### Tests

* **e2e:** assert the module page title by test id and exact text ([#940](https://github.com/MustardSeedNetworks/stem/issues/940)) ([970123c](https://github.com/MustardSeedNetworks/stem/commit/970123c916903ccbb208470d78bef8dd1753d7d4)), closes [#663](https://github.com/MustardSeedNetworks/stem/issues/663)
* **e2e:** cover RFC 2544 sub-test selection through the settings drawer ([#947](https://github.com/MustardSeedNetworks/stem/issues/947)) ([b163b9f](https://github.com/MustardSeedNetworks/stem/commit/b163b9f8b10c3226b8026d2676cba0fb8248274d)), closes [#642](https://github.com/MustardSeedNetworks/stem/issues/642)
* **e2e:** make mobile navigation reachable, and test it ([#950](https://github.com/MustardSeedNetworks/stem/issues/950)) ([d7dff27](https://github.com/MustardSeedNetworks/stem/commit/d7dff278e0a6beee8f1c72a30fdf0166c8443811)), closes [#639](https://github.com/MustardSeedNetworks/stem/issues/639)


### Miscellaneous

* **tokens:** make the opacity advisory mean what it says ([#944](https://github.com/MustardSeedNetworks/stem/issues/944)) ([8bf93d5](https://github.com/MustardSeedNetworks/stem/commit/8bf93d58024671ccc8927177838bb8ea9f97b7e9))

## [0.24.48](https://github.com/MustardSeedNetworks/stem/compare/v0.24.47...v0.24.48) (2026-09-01)


### Bug Fixes

* **ci:** make the issue-title gate clear itself and accept the house style ([#930](https://github.com/MustardSeedNetworks/stem/issues/930)) ([7c54ab2](https://github.com/MustardSeedNetworks/stem/commit/7c54ab26d35c0c7058ee2b7933f49939e27675b3))


### Continuous Integration

* never cancel a CI run on main ([#928](https://github.com/MustardSeedNetworks/stem/issues/928)) ([f12df4b](https://github.com/MustardSeedNetworks/stem/commit/f12df4b8dd49c9131e2457028670480447e8fdf4))


### Miscellaneous

* **deps:** lock file maintenance ([#904](https://github.com/MustardSeedNetworks/stem/issues/904)) ([4b7b0e1](https://github.com/MustardSeedNetworks/stem/commit/4b7b0e1743fcc528d735d5d329b255157dbecca6))

## [0.24.47](https://github.com/MustardSeedNetworks/stem/compare/v0.24.46...v0.24.47) (2026-08-31)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.102.5 ([#868](https://github.com/MustardSeedNetworks/stem/issues/868)) ([cb46c17](https://github.com/MustardSeedNetworks/stem/commit/cb46c1710837cfc4ca2bfc1cc96e0b44ee24cdc4))
* **deps:** update dependency @tanstack/react-query to v5.102.6 ([#876](https://github.com/MustardSeedNetworks/stem/issues/876)) ([218272e](https://github.com/MustardSeedNetworks/stem/commit/218272e28f24920e3b4c5ff6efda88ad5b2fcfda))
* **deps:** update dependency @tanstack/react-query to v5.102.7 ([#885](https://github.com/MustardSeedNetworks/stem/issues/885)) ([4342084](https://github.com/MustardSeedNetworks/stem/commit/4342084140d9ed45237fdc961fdd1a6e3ed829b3))
* **deps:** update dependency @tanstack/react-query to v5.102.8 ([#899](https://github.com/MustardSeedNetworks/stem/issues/899)) ([dfb8107](https://github.com/MustardSeedNetworks/stem/commit/dfb810726fc64bfba32772f27577498e5b08bf07))
* **i18n:** address the mode keys by namespace, not by a dotted prefix ([#923](https://github.com/MustardSeedNetworks/stem/issues/923)) ([7491506](https://github.com/MustardSeedNetworks/stem/commit/7491506aa109aea3db4892e7dc57051c08d93ee2))
* **recovery:** validate the instructions fields the panel actually renders ([#919](https://github.com/MustardSeedNetworks/stem/issues/919)) ([350c504](https://github.com/MustardSeedNetworks/stem/commit/350c50438cac10e566c0aa5cda06f6c4f23cae10))
* **services:** reject a nil dataplane context instead of panicking on it ([#873](https://github.com/MustardSeedNetworks/stem/issues/873)) ([3fe3cba](https://github.com/MustardSeedNetworks/stem/commit/3fe3cbae3aff587af69ef3efaf8cc7c6d2b73eeb))
* **test:** make failed C assertions fail the process ([#871](https://github.com/MustardSeedNetworks/stem/issues/871)) ([95236ac](https://github.com/MustardSeedNetworks/stem/commit/95236acc47439fe6b8d1d488255704180202c856)), closes [#870](https://github.com/MustardSeedNetworks/stem/issues/870)
* **ui:** detect the deadline from the signal, not the error name ([#917](https://github.com/MustardSeedNetworks/stem/issues/917)) ([72da76c](https://github.com/MustardSeedNetworks/stem/commit/72da76c28c6e25e06c644f2df9d56d418d267915))
* **ui:** validate the recovery-instructions body instead of casting it ([#896](https://github.com/MustardSeedNetworks/stem/issues/896)) ([2045212](https://github.com/MustardSeedNetworks/stem/commit/204521211d614f4f6e3fc36ac436c3575469e5ce)), closes [#895](https://github.com/MustardSeedNetworks/stem/issues/895)


### Tests

* **tui:** make the key handlers testable and delete twelve skips ([#911](https://github.com/MustardSeedNetworks/stem/issues/911)) ([3973f28](https://github.com/MustardSeedNetworks/stem/commit/3973f28ceb2dc11ace57c2b2f321459d1972cdf7))
* turn off Node's unused webstorage global instead of warning per file ([#875](https://github.com/MustardSeedNetworks/stem/issues/875)) ([54776ed](https://github.com/MustardSeedNetworks/stem/commit/54776ed72cff8ba09a66be93189352a5858f69be)), closes [#874](https://github.com/MustardSeedNetworks/stem/issues/874)
* **ui:** cover AuthGate and RoleChip, and make AuthGate's branches exhaustive ([#915](https://github.com/MustardSeedNetworks/stem/issues/915)) ([d3c2984](https://github.com/MustardSeedNetworks/stem/commit/d3c2984f56b53b9afe01bc49cae92d6a7ea27048))
* **ui:** cover the history store, logger, API guards and RoleGuard ([#888](https://github.com/MustardSeedNetworks/stem/issues/888)) ([c08bf56](https://github.com/MustardSeedNetworks/stem/commit/c08bf563082ed8515888cc10431d98822ad3f63a)), closes [#887](https://github.com/MustardSeedNetworks/stem/issues/887)
* **ui:** cover the role and module-settings contexts ([#894](https://github.com/MustardSeedNetworks/stem/issues/894)) ([622a109](https://github.com/MustardSeedNetworks/stem/commit/622a10946ea095421a65493c0485fbd27bfa095e)), closes [#893](https://github.com/MustardSeedNetworks/stem/issues/893)
* **ui:** coverage slice 4 — and two defects it found ([#909](https://github.com/MustardSeedNetworks/stem/issues/909)) ([2f1b293](https://github.com/MustardSeedNetworks/stem/commit/2f1b2937776f592a84ec4911953784c04186670b))


### Continuous Integration

* build and test stem on macOS ([#901](https://github.com/MustardSeedNetworks/stem/issues/901)) ([c50c4c6](https://github.com/MustardSeedNetworks/stem/commit/c50c4c6360a8276217075a6be92bba3376990007)), closes [#900](https://github.com/MustardSeedNetworks/stem/issues/900)
* delete the provenance-backfill release path ([#890](https://github.com/MustardSeedNetworks/stem/issues/890)) ([dab8da0](https://github.com/MustardSeedNetworks/stem/commit/dab8da023b02f55952e8cc626891b86efef1c691)), closes [#889](https://github.com/MustardSeedNetworks/stem/issues/889)
* fail the build on open High CodeQL alerts ([#892](https://github.com/MustardSeedNetworks/stem/issues/892)) ([b6e0bb5](https://github.com/MustardSeedNetworks/stem/commit/b6e0bb56d05d16fa03e5c07f11e5697f930a6910)), closes [#891](https://github.com/MustardSeedNetworks/stem/issues/891)
* gate stem's release workflow on its publish contract ([#921](https://github.com/MustardSeedNetworks/stem/issues/921)) ([5d4fe1b](https://github.com/MustardSeedNetworks/stem/commit/5d4fe1b8c05a4618e52dfef510fb4eec1a12f8cf))
* make release builds reproducible ([#925](https://github.com/MustardSeedNetworks/stem/issues/925)) ([d553c13](https://github.com/MustardSeedNetworks/stem/commit/d553c13cddffb25f121b19612c5804b69e6c7956))
* pin the dead-code analysis tools ([#903](https://github.com/MustardSeedNetworks/stem/issues/903)) ([6963ad9](https://github.com/MustardSeedNetworks/stem/commit/6963ad970ad9da803e17744107cbbf727f64f2d0)), closes [#902](https://github.com/MustardSeedNetworks/stem/issues/902)
* publish with goreleaser validation enabled and assert the tree is clean ([#884](https://github.com/MustardSeedNetworks/stem/issues/884)) ([b02cef8](https://github.com/MustardSeedNetworks/stem/commit/b02cef84e18b5fda9e48aa0bcad4f421aa3d74a7)), closes [#883](https://github.com/MustardSeedNetworks/stem/issues/883)
* require a pushed tag for a real release ([#882](https://github.com/MustardSeedNetworks/stem/issues/882)) ([4ccc868](https://github.com/MustardSeedNetworks/stem/commit/4ccc868f5efb1672a86b15d90330c660c9a2228d)), closes [#881](https://github.com/MustardSeedNetworks/stem/issues/881)
* stop checkout persisting credentials into the workspace ([#898](https://github.com/MustardSeedNetworks/stem/issues/898)) ([42490bd](https://github.com/MustardSeedNetworks/stem/commit/42490bd964d592705813e3647bdbb430c71b69d3)), closes [#897](https://github.com/MustardSeedNetworks/stem/issues/897)


### Miscellaneous

* **deps:** lock file maintenance ([#877](https://github.com/MustardSeedNetworks/stem/issues/877)) ([5a7a459](https://github.com/MustardSeedNetworks/stem/commit/5a7a4594d0f51fd35a1ee345075aacca82a6d084))
* **deps:** lock file maintenance ([#879](https://github.com/MustardSeedNetworks/stem/issues/879)) ([137f9c9](https://github.com/MustardSeedNetworks/stem/commit/137f9c90fedf12d6cb0ea4fdbe291bb8b82d66a5))
* **deps:** update dependency @biomejs/biome to v2.5.11 ([#912](https://github.com/MustardSeedNetworks/stem/issues/912)) ([d909a04](https://github.com/MustardSeedNetworks/stem/commit/d909a048758712afe3043192e382dac99c464016))
* **deps:** update dependency @biomejs/biome to v2.5.11 ([#913](https://github.com/MustardSeedNetworks/stem/issues/913)) ([0d61458](https://github.com/MustardSeedNetworks/stem/commit/0d61458ff6101c16831008355928d4576216110c))
* **deps:** update dependency @testing-library/react to v16.3.3 ([#905](https://github.com/MustardSeedNetworks/stem/issues/905)) ([a2a9201](https://github.com/MustardSeedNetworks/stem/commit/a2a9201fcdee77181b64bcc3cd2720c55a06077e))
* **deps:** update dependency @types/node to v26.4.0 ([#880](https://github.com/MustardSeedNetworks/stem/issues/880)) ([d96235e](https://github.com/MustardSeedNetworks/stem/commit/d96235e4b46a3a2cece74f9657b409f69a0ae8ee))
* **deps:** update dependency js-yaml to v5.4.1 ([#878](https://github.com/MustardSeedNetworks/stem/issues/878)) ([603be9c](https://github.com/MustardSeedNetworks/stem/commit/603be9ce8aa9e4b29d7f9b40b5df525e76f4d27b))
* **deps:** update dependency lint-staged to v17.4.1 ([#886](https://github.com/MustardSeedNetworks/stem/issues/886)) ([ec32f60](https://github.com/MustardSeedNetworks/stem/commit/ec32f60029c381558a0a95ae22603a014daa8ac6))
* **npm:** soak package releases for seven days before resolving them ([#907](https://github.com/MustardSeedNetworks/stem/issues/907)) ([7539c06](https://github.com/MustardSeedNetworks/stem/commit/7539c069e127b28d9a846074ecbf2f24716af59b))

## [0.24.46](https://github.com/MustardSeedNetworks/stem/compare/v0.24.45...v0.24.46) (2026-08-29)


### Features

* **ci:** gate the reflect hot path against throughput regressions ([#867](https://github.com/MustardSeedNetworks/stem/issues/867)) ([ea55737](https://github.com/MustardSeedNetworks/stem/commit/ea55737370a921c3b1c202b6736b1f18f8daeea7))


### Continuous Integration

* drop the Codecov upload, keep the local coverage gate ([#865](https://github.com/MustardSeedNetworks/stem/issues/865)) ([ad1f3d2](https://github.com/MustardSeedNetworks/stem/commit/ad1f3d277c3e2cbc6188f883de69080afd7ad02a)), closes [#864](https://github.com/MustardSeedNetworks/stem/issues/864)

## [0.24.45](https://github.com/MustardSeedNetworks/stem/compare/v0.24.44...v0.24.45) (2026-08-28)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.102.4 ([#862](https://github.com/MustardSeedNetworks/stem/issues/862)) ([c37e5cc](https://github.com/MustardSeedNetworks/stem/commit/c37e5cca20e8d03b0e39c815abef7245594c017e))

## [0.24.44](https://github.com/MustardSeedNetworks/stem/compare/v0.24.43...v0.24.44) (2026-08-28)


### Bug Fixes

* **ci:** download the artifact the gate actually produces ([#850](https://github.com/MustardSeedNetworks/stem/issues/850)) ([9f95dc7](https://github.com/MustardSeedNetworks/stem/commit/9f95dc70f7097d74e71100fb1d81777276bc0956)), closes [#849](https://github.com/MustardSeedNetworks/stem/issues/849)


### Continuous Integration

* fail loudly when a SARIF upload fails ([#852](https://github.com/MustardSeedNetworks/stem/issues/852)) ([f51dc17](https://github.com/MustardSeedNetworks/stem/commit/f51dc17e494f90730c2eabb8ff2195f4e8cf69c5)), closes [#851](https://github.com/MustardSeedNetworks/stem/issues/851)
* **storybook:** render real strings, and stop losing the runner mid-run ([#848](https://github.com/MustardSeedNetworks/stem/issues/848)) ([b4cf3fe](https://github.com/MustardSeedNetworks/stem/commit/b4cf3fe868703a5e47a646844ce20e4b47462fe4)), closes [#847](https://github.com/MustardSeedNetworks/stem/issues/847)


### Miscellaneous

* **deps:** lock file maintenance ([#853](https://github.com/MustardSeedNetworks/stem/issues/853)) ([b80343c](https://github.com/MustardSeedNetworks/stem/commit/b80343c0c90bf5f5475da2581e490365bc0f8204))
* **deps:** lock file maintenance ([#856](https://github.com/MustardSeedNetworks/stem/issues/856)) ([5aa9801](https://github.com/MustardSeedNetworks/stem/commit/5aa98013397f9fa32baa4e1cd4f97a4beabc547a))
* **deps:** update dependency js-yaml to v5.4.0 ([#855](https://github.com/MustardSeedNetworks/stem/issues/855)) ([e7722d4](https://github.com/MustardSeedNetworks/stem/commit/e7722d47c783a793c82e51523d54d78f410ad794))
* **deps:** update module github.com/golangci/golangci-lint/v2/cmd/golangci-lint to v2.13.2 ([#837](https://github.com/MustardSeedNetworks/stem/issues/837)) ([187ab9a](https://github.com/MustardSeedNetworks/stem/commit/187ab9ade8b0aef66a6fce30417474410086e35a))

## [0.24.43](https://github.com/MustardSeedNetworks/stem/compare/v0.24.42...v0.24.43) (2026-08-28)


### Continuous Integration

* use the App Client ID instead of the deprecated app-id input ([#842](https://github.com/MustardSeedNetworks/stem/issues/842)) ([7bacd8d](https://github.com/MustardSeedNetworks/stem/commit/7bacd8d9248d64052ce053003b95cfa174fafa72))


### Miscellaneous

* **deps:** lock file maintenance ([#845](https://github.com/MustardSeedNetworks/stem/issues/845)) ([3a11db1](https://github.com/MustardSeedNetworks/stem/commit/3a11db1223367fddc924a5bdc49f4c123cd0aeb7))

## [0.24.42](https://github.com/MustardSeedNetworks/stem/compare/v0.24.41...v0.24.42) (2026-08-28)


### Continuous Integration

* compile and test Windows ([#836](https://github.com/MustardSeedNetworks/stem/issues/836)) ([30e7288](https://github.com/MustardSeedNetworks/stem/commit/30e7288e56573dd9bc6436eac89160f3e8f5273a)), closes [#835](https://github.com/MustardSeedNetworks/stem/issues/835)


### Miscellaneous

* **deps:** lock file maintenance ([#840](https://github.com/MustardSeedNetworks/stem/issues/840)) ([25be061](https://github.com/MustardSeedNetworks/stem/commit/25be0613606c87b1b9eb2f5f587b6c4f2286fa62))
* **deps:** update github actions ([#841](https://github.com/MustardSeedNetworks/stem/issues/841)) ([82611ca](https://github.com/MustardSeedNetworks/stem/commit/82611ca2b43365e7333f334cb3e73d39ef724d1b))

## [0.24.41](https://github.com/MustardSeedNetworks/stem/compare/v0.24.40...v0.24.41) (2026-08-27)


### Bug Fixes

* **c:** clear the 83 clang-tidy findings and make the C lint gate blocking ([#831](https://github.com/MustardSeedNetworks/stem/issues/831)) ([36d6409](https://github.com/MustardSeedNetworks/stem/commit/36d64098ca07c59b7a7e39660a6da60de947efbb)), closes [#830](https://github.com/MustardSeedNetworks/stem/issues/830)
* **c:** repair the C toolchain so clang-tidy analyses real code ([#823](https://github.com/MustardSeedNetworks/stem/issues/823)) ([ffc9124](https://github.com/MustardSeedNetworks/stem/commit/ffc9124037a52654825221f9536cce63e1694094))
* **deps:** update dependency @tanstack/react-query to v5.102.3 ([#832](https://github.com/MustardSeedNetworks/stem/issues/832)) ([dfbde63](https://github.com/MustardSeedNetworks/stem/commit/dfbde6360e6755a2b1505dfc4ac87b97c97f1655))


### Continuous Integration

* adopt shared-workflow v1.8.0 ([#817](https://github.com/MustardSeedNetworks/stem/issues/817)) ([4ff8a09](https://github.com/MustardSeedNetworks/stem/commit/4ff8a0903159a4c35a2cdc974bff6567116e4d58))
* assert the version smoke test instead of discarding it ([#827](https://github.com/MustardSeedNetworks/stem/issues/827)) ([f11d26c](https://github.com/MustardSeedNetworks/stem/commit/f11d26cc366813c39803e12dde93427a5ddd97c5))
* make .nvmrc the only source for the Node version ([#819](https://github.com/MustardSeedNetworks/stem/issues/819)) ([f23bcf8](https://github.com/MustardSeedNetworks/stem/commit/f23bcf8bbecd5265277d1e2c4a67a30ad60f157c))
* make gate implementations trigger the gates they implement ([#812](https://github.com/MustardSeedNetworks/stem/issues/812)) ([cd2617b](https://github.com/MustardSeedNetworks/stem/commit/cd2617bc3b0614c2261030da961e59946552db67))
* refuse to release a tag whose commit never passed CI ([#821](https://github.com/MustardSeedNetworks/stem/issues/821)) ([17d3f0a](https://github.com/MustardSeedNetworks/stem/commit/17d3f0a9cba3887ae30b91ef9967059f32721bde))
* run the frontend unit tests that CI never ran ([#825](https://github.com/MustardSeedNetworks/stem/issues/825)) ([68624e5](https://github.com/MustardSeedNetworks/stem/commit/68624e548e16a0f189c5dd1b42eaf5bc6ecf87fd))
* stop backend-only PRs from skipping Build, Darwin and E2E ([#813](https://github.com/MustardSeedNetworks/stem/issues/813)) ([ab68ea3](https://github.com/MustardSeedNetworks/stem/commit/ab68ea38715dab673d35a5165f4f08e0a9184278))


### Miscellaneous

* **deps:** lock file maintenance ([#834](https://github.com/MustardSeedNetworks/stem/issues/834)) ([4aab961](https://github.com/MustardSeedNetworks/stem/commit/4aab961c6e1c0212272128fa883a43ab6e7290c0))
* **deps:** update dependency @types/node to v26.3.0 ([#833](https://github.com/MustardSeedNetworks/stem/issues/833)) ([364a8d7](https://github.com/MustardSeedNetworks/stem/commit/364a8d7624a790f540986b83b8d86f4773d17135))

## [0.24.40](https://github.com/MustardSeedNetworks/stem/compare/v0.24.39...v0.24.40) (2026-08-27)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.34.0 ([#805](https://github.com/MustardSeedNetworks/stem/issues/805)) ([2793db0](https://github.com/MustardSeedNetworks/stem/commit/2793db0d73de377910546727db2a7eff25b9c9e6))
* **deps:** update module github.com/go-webauthn/webauthn to v0.18.0 ([#810](https://github.com/MustardSeedNetworks/stem/issues/810)) ([10ebdbb](https://github.com/MustardSeedNetworks/stem/commit/10ebdbb5c59fffccdfef90e0378c2f60d158f482))


### Code Refactoring

* **logging:** give the failed-login tracker an owner instead of a global ([#808](https://github.com/MustardSeedNetworks/stem/issues/808)) ([d7b406a](https://github.com/MustardSeedNetworks/stem/commit/d7b406ad3a756570b8b38c39e765e89145f9100c)), closes [#797](https://github.com/MustardSeedNetworks/stem/issues/797) [#807](https://github.com/MustardSeedNetworks/stem/issues/807)


### Continuous Integration

* **lint:** stop discarding the Linux lint result, and bump the image ([#809](https://github.com/MustardSeedNetworks/stem/issues/809)) ([b947f6d](https://github.com/MustardSeedNetworks/stem/commit/b947f6d84a88b6de371bae9a266bb1ceb2e35512))


### Miscellaneous

* **deps:** lock file maintenance ([#811](https://github.com/MustardSeedNetworks/stem/issues/811)) ([04de264](https://github.com/MustardSeedNetworks/stem/commit/04de26435113c78dfc5878d629a30349dcee2ffa))

## [0.24.39](https://github.com/MustardSeedNetworks/stem/compare/v0.24.38...v0.24.39) (2026-08-27)


### Bug Fixes

* **deps:** update dependency @tanstack/react-query to v5.102.1 ([#793](https://github.com/MustardSeedNetworks/stem/issues/793)) ([185762e](https://github.com/MustardSeedNetworks/stem/commit/185762e153f00c91da6e1cab4e13662eef5cfb11))
* **deps:** update dependency @tanstack/react-query to v5.102.2 ([#800](https://github.com/MustardSeedNetworks/stem/issues/800)) ([5f93c37](https://github.com/MustardSeedNetworks/stem/commit/5f93c37461d2d2a8a6a9d0894e0b88e4d6de9b4b))


### Code Refactoring

* remove two dead packages, move locales to the frontend ([#798](https://github.com/MustardSeedNetworks/stem/issues/798)) ([99725cd](https://github.com/MustardSeedNetworks/stem/commit/99725cd686e52b622bbd54d20c54515c351fa1ee))


### Continuous Integration

* **dead-code:** make one step actually gate, on reachability ([#799](https://github.com/MustardSeedNetworks/stem/issues/799)) ([7b80648](https://github.com/MustardSeedNetworks/stem/commit/7b80648ee70b86768a68836db6ad35904435b954))


### Miscellaneous

* **deps:** lock file maintenance ([#795](https://github.com/MustardSeedNetworks/stem/issues/795)) ([55ddcfc](https://github.com/MustardSeedNetworks/stem/commit/55ddcfc2ea431c2a91f963133a588dced062d802))
* **deps:** lock file maintenance ([#804](https://github.com/MustardSeedNetworks/stem/issues/804)) ([0588faf](https://github.com/MustardSeedNetworks/stem/commit/0588faf246fb04e48d27fec572bed1deb7a19e3b))
* **deps:** update dependency @types/react-dom to v19.2.5 ([#802](https://github.com/MustardSeedNetworks/stem/issues/802)) ([b099584](https://github.com/MustardSeedNetworks/stem/commit/b0995848dbc7180208b8841dbe4eed2efd7193e4))
* **deps:** update module github.com/securego/gosec/v2/cmd/gosec to v2.29.0 ([#794](https://github.com/MustardSeedNetworks/stem/issues/794)) ([4e1dec0](https://github.com/MustardSeedNetworks/stem/commit/4e1dec030a85bc71ea5cb37d2e9a2a76e0c8104f))
* **deps:** update node.js to v26.8.0 ([#801](https://github.com/MustardSeedNetworks/stem/issues/801)) ([a5c6732](https://github.com/MustardSeedNetworks/stem/commit/a5c6732133f649f8aee1d8d7763cfe135e8007ae))
* **deps:** update node.js to v26.8.1 ([#803](https://github.com/MustardSeedNetworks/stem/issues/803)) ([fe8c54e](https://github.com/MustardSeedNetworks/stem/commit/fe8c54e176682240f45b2ef19c472c5f675c7fdb))

## [0.24.38](https://github.com/MustardSeedNetworks/stem/compare/v0.24.37...v0.24.38) (2026-08-26)


### Bug Fixes

* **api:** detect an in-use port by the Winsock errno on Windows ([#791](https://github.com/MustardSeedNetworks/stem/issues/791)) ([5d7166c](https://github.com/MustardSeedNetworks/stem/commit/5d7166c053545ff2cce13457b670bda6fd9465f5)), closes [#782](https://github.com/MustardSeedNetworks/stem/issues/782)

## [0.24.37](https://github.com/MustardSeedNetworks/stem/compare/v0.24.36...v0.24.37) (2026-08-26)


### Features

* **ci:** run the 37 Storybook stories, and gate on them ([#781](https://github.com/MustardSeedNetworks/stem/issues/781)) ([e123353](https://github.com/MustardSeedNetworks/stem/commit/e123353843769c4ac0e68d79b7bb5ec59fcd8bb9)), closes [#640](https://github.com/MustardSeedNetworks/stem/issues/640)


### Bug Fixes

* **ci:** make clang-format enforce, and cppcheck report honestly ([#777](https://github.com/MustardSeedNetworks/stem/issues/777)) ([5be254f](https://github.com/MustardSeedNetworks/stem/commit/5be254f2473841000c13d10c613208bddfeb1af4)), closes [#776](https://github.com/MustardSeedNetworks/stem/issues/776)
* **ci:** request the workflows scope for the release-please token ([#787](https://github.com/MustardSeedNetworks/stem/issues/787)) ([fdbc425](https://github.com/MustardSeedNetworks/stem/commit/fdbc42524362d6b831e48230451011571acd88b6))
* **deps:** update dependency @tanstack/react-query to v5.102.0 ([#785](https://github.com/MustardSeedNetworks/stem/issues/785)) ([a2433f2](https://github.com/MustardSeedNetworks/stem/commit/a2433f2b4f516a9964da8eec85a7cb63ae325482))
* **deps:** update dependency react-hook-form to v7.86.0 ([#771](https://github.com/MustardSeedNetworks/stem/issues/771)) ([2f1e940](https://github.com/MustardSeedNetworks/stem/commit/2f1e940750ef8161fff4206ebda9a9d6cb1b754e))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.5.1 ([#770](https://github.com/MustardSeedNetworks/stem/issues/770)) ([dd4b9b7](https://github.com/MustardSeedNetworks/stem/commit/dd4b9b73ef1c34877216afa29052d88091427c7e))
* **deps:** update module github.com/mustardseednetworks/foundation to v0.5.2 ([#772](https://github.com/MustardSeedNetworks/stem/issues/772)) ([3fc7a34](https://github.com/MustardSeedNetworks/stem/commit/3fc7a340e8e55709a6fad37a1c9cff5fe34909e3))
* **i18n:** make the gate tell the truth ([#764](https://github.com/MustardSeedNetworks/stem/issues/764)) ([eb78b30](https://github.com/MustardSeedNetworks/stem/commit/eb78b3035447d7ec507f555b1d50426d6b71a40d))
* **i18n:** use semgrep for the fallback rules instead of hand-written regex ([#767](https://github.com/MustardSeedNetworks/stem/issues/767)) ([5176bde](https://github.com/MustardSeedNetworks/stem/commit/5176bde90f519152900f78f174bc126ba34af8e5))


### Tests

* **i18n:** assert real locale copy on the four uncovered surfaces ([#778](https://github.com/MustardSeedNetworks/stem/issues/778)) ([a50dc0c](https://github.com/MustardSeedNetworks/stem/commit/a50dc0c452c2339ed77bda91beb835cf1c784cd2)), closes [#759](https://github.com/MustardSeedNetworks/stem/issues/759)
* **i18n:** assert real locale copy on the login screen and the sidebar ([#769](https://github.com/MustardSeedNetworks/stem/issues/769)) ([b14cf92](https://github.com/MustardSeedNetworks/stem/commit/b14cf92be0225b0127dfb7aaf3796d2db8d784e6))


### Continuous Integration

* run the C gates weekly, and record the cppcheck version ([#783](https://github.com/MustardSeedNetworks/stem/issues/783)) ([98b8557](https://github.com/MustardSeedNetworks/stem/commit/98b8557f5ec7de778e420bf98e40df160ecaac37)), closes [#780](https://github.com/MustardSeedNetworks/stem/issues/780) [#776](https://github.com/MustardSeedNetworks/stem/issues/776)


### Miscellaneous

* **deps:** lock file maintenance ([#766](https://github.com/MustardSeedNetworks/stem/issues/766)) ([fe1007d](https://github.com/MustardSeedNetworks/stem/commit/fe1007da3ce07f4dd6fe3ff843d9c7eba997aea4))
* **deps:** lock file maintenance ([#768](https://github.com/MustardSeedNetworks/stem/issues/768)) ([d6b0908](https://github.com/MustardSeedNetworks/stem/commit/d6b09082501cb54d094184783953efe3c6821942))
* **deps:** lock file maintenance ([#775](https://github.com/MustardSeedNetworks/stem/issues/775)) ([2bf2cac](https://github.com/MustardSeedNetworks/stem/commit/2bf2cac1029bf4a970f994ecd4a79d592ee1b239))
* **deps:** lock file maintenance ([#784](https://github.com/MustardSeedNetworks/stem/issues/784)) ([87146b0](https://github.com/MustardSeedNetworks/stem/commit/87146b05e32b4536d8d0d2dbe1585d990d99fa16))
* **deps:** lock file maintenance ([#786](https://github.com/MustardSeedNetworks/stem/issues/786)) ([a8869ae](https://github.com/MustardSeedNetworks/stem/commit/a8869aee967240bd0d2804578ffa40b4bd958e95))
* **deps:** lock file maintenance ([#788](https://github.com/MustardSeedNetworks/stem/issues/788)) ([2860684](https://github.com/MustardSeedNetworks/stem/commit/2860684342a70705635d46d2b7df6ccdfc9d7a6c))
* **deps:** update dependency fast-uri to v4.1.3 ([#789](https://github.com/MustardSeedNetworks/stem/issues/789)) ([824b665](https://github.com/MustardSeedNetworks/stem/commit/824b66507e5ce40db6122fc5e5de4979f21594ba))
* **i18n:** adopt the shared gate from MustardSeedNetworks/.github ([#774](https://github.com/MustardSeedNetworks/stem/issues/774)) ([3e6b3e6](https://github.com/MustardSeedNetworks/stem/commit/3e6b3e6f393021e4983399739dc8a6b3c8d482cc)), closes [#773](https://github.com/MustardSeedNetworks/stem/issues/773)
* **i18n:** remove the --ratchet remnants ([#765](https://github.com/MustardSeedNetworks/stem/issues/765)) ([b74a419](https://github.com/MustardSeedNetworks/stem/commit/b74a4190be982ef89f84a780ae1bc1a61d8bfc30))

## [0.24.36](https://github.com/MustardSeedNetworks/stem/compare/v0.24.35...v0.24.36) (2026-08-24)


### Bug Fixes

* **i18n:** localize the last hardcoded strings and make the check block ([#762](https://github.com/MustardSeedNetworks/stem/issues/762)) ([c06b1f4](https://github.com/MustardSeedNetworks/stem/commit/c06b1f4074945250ff97945fb75d9a92798d5c2f))
* **i18n:** remove banned t('key', 'fallback') sites ([#756](https://github.com/MustardSeedNetworks/stem/issues/756)) ([cf53a4f](https://github.com/MustardSeedNetworks/stem/commit/cf53a4fcd668c459b2e1f0f4cc0c83835a3935e0))
* **ui:** typecheck Storybook stories ([#758](https://github.com/MustardSeedNetworks/stem/issues/758)) ([de4712b](https://github.com/MustardSeedNetworks/stem/commit/de4712b1e70b0041c7da663f0bdf23a629e53817))


### Miscellaneous

* **deps:** update dependency @biomejs/biome to v2.5.10 ([#757](https://github.com/MustardSeedNetworks/stem/issues/757)) ([0dc7d0a](https://github.com/MustardSeedNetworks/stem/commit/0dc7d0ae5358d538ff0caea682bbdff98a66465a))

## [0.24.35](https://github.com/MustardSeedNetworks/stem/compare/v0.24.34...v0.24.35) (2026-08-24)


### Bug Fixes

* **i18n:** assert exact pins instead of a hardcoded version target ([#749](https://github.com/MustardSeedNetworks/stem/issues/749)) ([128760b](https://github.com/MustardSeedNetworks/stem/commit/128760be4eca30e1efcb5cc5e28f9ed4119e068e))

## [0.24.34](https://github.com/MustardSeedNetworks/stem/compare/v0.24.33...v0.24.34) (2026-08-23)


### Miscellaneous

* **deps:** move to Go 1.27.0 ([#745](https://github.com/MustardSeedNetworks/stem/issues/745)) ([11c8d1f](https://github.com/MustardSeedNetworks/stem/commit/11c8d1fa624f1dae91ac1966a423a53da3f6314e))

## [0.24.33](https://github.com/MustardSeedNetworks/stem/compare/v0.24.32...v0.24.33) (2026-08-23)


### Miscellaneous

* **deps:** lock file maintenance ([#743](https://github.com/MustardSeedNetworks/stem/issues/743)) ([864073d](https://github.com/MustardSeedNetworks/stem/commit/864073d93d05d919a081d5732d95d064a34fd8df))
* **deps:** update dependency @vitejs/plugin-react to v6.1.0 ([#738](https://github.com/MustardSeedNetworks/stem/issues/738)) ([9a15360](https://github.com/MustardSeedNetworks/stem/commit/9a15360331d92b7a5ab0b71779dcf4760fe4b952))

## [0.24.32](https://github.com/MustardSeedNetworks/stem/compare/v0.24.31...v0.24.32) (2026-08-23)


### Miscellaneous

* **deps:** update dependency vite to v8.2.2 ([#737](https://github.com/MustardSeedNetworks/stem/issues/737)) ([6d0fc10](https://github.com/MustardSeedNetworks/stem/commit/6d0fc107c9230b88b040732791bc0d4fec6520dd))

## [0.24.31](https://github.com/MustardSeedNetworks/stem/compare/v0.24.30...v0.24.31) (2026-08-22)


### Miscellaneous

* **deps:** lock file maintenance ([#735](https://github.com/MustardSeedNetworks/stem/issues/735)) ([6b36acd](https://github.com/MustardSeedNetworks/stem/commit/6b36acdd0f386f49bb85cd8f9d1b300716280d1c))

## [0.24.30](https://github.com/MustardSeedNetworks/stem/compare/v0.24.29...v0.24.30) (2026-08-22)


### Continuous Integration

* serialise Release Please so concurrent runs stop racing the ref ([#733](https://github.com/MustardSeedNetworks/stem/issues/733)) ([3f0dcc7](https://github.com/MustardSeedNetworks/stem/commit/3f0dcc71e778469b972ab8d70046bd41c45b366c))

## [0.24.29](https://github.com/MustardSeedNetworks/stem/compare/v0.24.28...v0.24.29) (2026-08-22)


### Bug Fixes

* **deps:** update dependency lucide-react to v1.33.0 ([#722](https://github.com/MustardSeedNetworks/stem/issues/722)) ([eea9112](https://github.com/MustardSeedNetworks/stem/commit/eea911217acdd843c71b4e4aa7892cbd77945cb5))

## [0.24.28](https://github.com/MustardSeedNetworks/stem/compare/v0.24.27...v0.24.28) (2026-08-22)


### Bug Fixes

* **deps:** update dependency react-hook-form to v7.86.0 ([#723](https://github.com/MustardSeedNetworks/stem/issues/723)) ([e50ad03](https://github.com/MustardSeedNetworks/stem/commit/e50ad033979cb00ccd195988a001bf49b21527d3))

## [0.24.27](https://github.com/MustardSeedNetworks/stem/compare/v0.24.26...v0.24.27) (2026-08-22)


### Miscellaneous

* **deps:** lock file maintenance ([#726](https://github.com/MustardSeedNetworks/stem/issues/726)) ([d1866e9](https://github.com/MustardSeedNetworks/stem/commit/d1866e923f3e5d61f2bfffa617355e6bd8ede39d))

## [0.24.26](https://github.com/MustardSeedNetworks/stem/compare/v0.24.25...v0.24.26) (2026-08-22)


### Bug Fixes

* **deps:** update dependency i18next to v26.4.0 ([#721](https://github.com/MustardSeedNetworks/stem/issues/721)) ([38500b9](https://github.com/MustardSeedNetworks/stem/commit/38500b9089d587fef9a6679ced829efd567d5ab1))
* **deps:** update dependency immer to v11.1.18 ([#718](https://github.com/MustardSeedNetworks/stem/issues/718)) ([755d9fb](https://github.com/MustardSeedNetworks/stem/commit/755d9fb72f73a4d4f1be1a110cfb6e7f5e83794b))
* **deps:** update dependency react-i18next to v17.0.12 ([#719](https://github.com/MustardSeedNetworks/stem/issues/719)) ([ce03e5a](https://github.com/MustardSeedNetworks/stem/commit/ce03e5a3c7081fc97c48f97405c64273ae9d11ec))


### Miscellaneous

* **deps:** lock file maintenance ([#724](https://github.com/MustardSeedNetworks/stem/issues/724)) ([f41b705](https://github.com/MustardSeedNetworks/stem/commit/f41b70525b4bc0ba170839fc6fe0499420104dda))
* **deps:** update dependency @biomejs/biome to v2.5.10 ([#715](https://github.com/MustardSeedNetworks/stem/issues/715)) ([cc597be](https://github.com/MustardSeedNetworks/stem/commit/cc597beeb1aeb21f959306326fdb8e6590977093))
* **deps:** update dependency @vitejs/plugin-react to v6.1.0 ([#720](https://github.com/MustardSeedNetworks/stem/issues/720)) ([7c65a9e](https://github.com/MustardSeedNetworks/stem/commit/7c65a9ed959681b1bc7142c8590b59c8f6d1d2f3))
* **deps:** update frontend toolchain ([#716](https://github.com/MustardSeedNetworks/stem/issues/716)) ([8079bac](https://github.com/MustardSeedNetworks/stem/commit/8079bac9eeac772f48e3a6fcf2495ebcf8ade36c))
* **deps:** update storybook monorepo to v10.5.10 ([#717](https://github.com/MustardSeedNetworks/stem/issues/717)) ([2bbe0e3](https://github.com/MustardSeedNetworks/stem/commit/2bbe0e32d0c22e02b3fe22b3a4843d3b6d93b470))

## [0.24.25](https://github.com/MustardSeedNetworks/stem/compare/v0.24.24...v0.24.25) (2026-08-22)


### Bug Fixes

* **deps:** let npm regenerate the lockfile, which unblocks Renovate ([#713](https://github.com/MustardSeedNetworks/stem/issues/713)) ([6832aca](https://github.com/MustardSeedNetworks/stem/commit/6832acae9aa0c40d022df696c7c9e75dfd0f5ac0))

## [0.24.24](https://github.com/MustardSeedNetworks/stem/compare/v0.24.23...v0.24.24) (2026-08-22)


### Continuous Integration

* exempt bots from the issue-title lint ([#710](https://github.com/MustardSeedNetworks/stem/issues/710)) ([68e3b64](https://github.com/MustardSeedNetworks/stem/commit/68e3b64bdb78fd91d292d288d0d6fbb7a142c107))


### Miscellaneous

* **deps:** update dependency @biomejs/biome to v2.5.9 ([#711](https://github.com/MustardSeedNetworks/stem/issues/711)) ([90b606d](https://github.com/MustardSeedNetworks/stem/commit/90b606dc415dac259ee9414e0d5a47cdb9f26598))

## [0.24.23](https://github.com/MustardSeedNetworks/stem/compare/v0.24.22...v0.24.23) (2026-08-21)


### Miscellaneous

* **deps:** update immer to 11.1.17 ([#708](https://github.com/MustardSeedNetworks/stem/issues/708)) ([74b8ae3](https://github.com/MustardSeedNetworks/stem/commit/74b8ae36a719aaab417f4fd83dc236b56cf0d601))

## [0.24.22](https://github.com/MustardSeedNetworks/stem/compare/v0.24.21...v0.24.22) (2026-08-21)


### Miscellaneous

* **deps:** update github actions ([#680](https://github.com/MustardSeedNetworks/stem/issues/680)) ([a9219b0](https://github.com/MustardSeedNetworks/stem/commit/a9219b0edeb3c073ec6768c859d06bf08eb42909))
* **deps:** update module honnef.co/go/tools/cmd/staticcheck to v0.8.1 ([#706](https://github.com/MustardSeedNetworks/stem/issues/706)) ([3996b48](https://github.com/MustardSeedNetworks/stem/commit/3996b4895ef945659bcdef44f43e9d592b37b7b4))

## [0.24.21](https://github.com/MustardSeedNetworks/stem/compare/v0.24.20...v0.24.21) (2026-08-21)


### Bug Fixes

* **ui:** default RecordRow to unknown state, not ok ([#674](https://github.com/MustardSeedNetworks/stem/issues/674)) ([b3ae1e2](https://github.com/MustardSeedNetworks/stem/commit/b3ae1e2a73284d1e8c2213fc708a4ec17889cabd))


### Code Refactoring

* **contexts:** drop the memos the React Compiler already provides ([#702](https://github.com/MustardSeedNetworks/stem/issues/702)) ([a9ef05c](https://github.com/MustardSeedNetworks/stem/commit/a9ef05caf7b01457df973af992a5dd1da12213fe))


### Continuous Integration

* refuse to start tests while orphaned test binaries are running ([#701](https://github.com/MustardSeedNetworks/stem/issues/701)) ([5e6def4](https://github.com/MustardSeedNetworks/stem/commit/5e6def4b06d69da0dbec7aa6e98cd274d590bf9e))


### Miscellaneous

* **deps:** update dependency @babel/core to v8 ([#695](https://github.com/MustardSeedNetworks/stem/issues/695)) ([93a80fe](https://github.com/MustardSeedNetworks/stem/commit/93a80fe56e3ebaf5bdc1ffd52c396c55edcfbd3a))

## [0.24.20](https://github.com/MustardSeedNetworks/stem/compare/v0.24.19...v0.24.20) (2026-08-21)


### Bug Fixes

* **test:** run the React Compiler in vitest, so tests exercise what ships ([#697](https://github.com/MustardSeedNetworks/stem/issues/697)) ([5271812](https://github.com/MustardSeedNetworks/stem/commit/5271812f46b3fa9b07dbd453c3f4d93ce7fff675))

## [0.24.19](https://github.com/MustardSeedNetworks/stem/compare/v0.24.18...v0.24.19) (2026-08-20)


### Features

* **build:** enable the React Compiler, keeping every existing memo ([#694](https://github.com/MustardSeedNetworks/stem/issues/694)) ([3500c32](https://github.com/MustardSeedNetworks/stem/commit/3500c32b79ba29b6c13cf283ebc6792b3b447297))


### Bug Fixes

* **lint:** scope Biome's dist, build and coverage excludes to where they land ([#686](https://github.com/MustardSeedNetworks/stem/issues/686)) ([eda86f4](https://github.com/MustardSeedNetworks/stem/commit/eda86f4b777bbd9dadb2851d81973d24bdbcd524))


### Miscellaneous

* **deps:** update module github.com/golangci/golangci-lint/v2/cmd/golangci-lint to v2.13.1 ([#693](https://github.com/MustardSeedNetworks/stem/issues/693)) ([a573794](https://github.com/MustardSeedNetworks/stem/commit/a573794f878eb42806489d094b61d5bd0f3742b4))
* **deps:** update module honnef.co/go/tools/cmd/staticcheck to v0.8.0 ([#691](https://github.com/MustardSeedNetworks/stem/issues/691)) ([865fea8](https://github.com/MustardSeedNetworks/stem/commit/865fea8eaaa547cec6b7421ba83d0195cf1d6899))
* **ts:** adopt verbatimModuleSyntax and gate the fleet's strictness contract ([#692](https://github.com/MustardSeedNetworks/stem/issues/692)) ([3212dd8](https://github.com/MustardSeedNetworks/stem/commit/3212dd885906a94d5dbbc7ebd04c180251a7cbb1))
* **ts:** turn on noUncheckedIndexedAccess, and cover the focus trap it touched ([#688](https://github.com/MustardSeedNetworks/stem/issues/688)) ([7349df7](https://github.com/MustardSeedNetworks/stem/commit/7349df7dde9a6a945061a04b9168271f38e0691a)), closes [#658](https://github.com/MustardSeedNetworks/stem/issues/658)

## [0.24.18](https://github.com/MustardSeedNetworks/stem/compare/v0.24.17...v0.24.18) (2026-08-20)


### Features

* **i18n:** translate the RFC 2544 config form and share its two drifted parts ([#679](https://github.com/MustardSeedNetworks/stem/issues/679)) ([6d08b18](https://github.com/MustardSeedNetworks/stem/commit/6d08b18bd0a64feca1c816877bb6c853ee92b2e9)), closes [#668](https://github.com/MustardSeedNetworks/stem/issues/668)
* **i18n:** translate the RFC 6349 and TSN forms, closing the seven ([#685](https://github.com/MustardSeedNetworks/stem/issues/685)) ([236a1aa](https://github.com/MustardSeedNetworks/stem/commit/236a1aa81ec2dcb772e2912ff396bb8d3a181a2a)), closes [#668](https://github.com/MustardSeedNetworks/stem/issues/668)
* **i18n:** translate the TrafficGen, Y.1731 and RFC 2889 forms ([#684](https://github.com/MustardSeedNetworks/stem/issues/684)) ([c8c1aa9](https://github.com/MustardSeedNetworks/stem/commit/c8c1aa9ca2dd2d27667fb4a8277d42f2d04a3d7e)), closes [#668](https://github.com/MustardSeedNetworks/stem/issues/668)
* **i18n:** translate the Y.1564 config form and share two more copied parts ([#683](https://github.com/MustardSeedNetworks/stem/issues/683)) ([3971441](https://github.com/MustardSeedNetworks/stem/commit/3971441e1a7a97c856614551d1e14b4a3e675551)), closes [#668](https://github.com/MustardSeedNetworks/stem/issues/668)


### Bug Fixes

* **deps:** update module modernc.org/sqlite to v1.57.0 ([#678](https://github.com/MustardSeedNetworks/stem/issues/678)) ([20971f8](https://github.com/MustardSeedNetworks/stem/commit/20971f8e67dd0a5213954829bb5474e731569d1d))


### Miscellaneous

* **deps:** update module github.com/golangci/golangci-lint/v2/cmd/golangci-lint to v2.13.0 ([#681](https://github.com/MustardSeedNetworks/stem/issues/681)) ([0e86e4b](https://github.com/MustardSeedNetworks/stem/commit/0e86e4b10d9d4cc098be7728e1785f8c167eb6e8))

## [0.24.17](https://github.com/MustardSeedNetworks/stem/compare/v0.24.16...v0.24.17) (2026-08-18)


### Bug Fixes

* **e2e:** stop the suite exhausting its own per-IP API rate limit ([#673](https://github.com/MustardSeedNetworks/stem/issues/673)) ([918fdd6](https://github.com/MustardSeedNetworks/stem/commit/918fdd680f0b12fd3051e0190b9302ac2971e936))


### Miscellaneous

* **deps:** lock file maintenance ([#676](https://github.com/MustardSeedNetworks/stem/issues/676)) ([4ea54e6](https://github.com/MustardSeedNetworks/stem/commit/4ea54e65fa39fc96f58c74a553b8ac50f683f3dc))

## [0.24.16](https://github.com/MustardSeedNetworks/stem/compare/v0.24.15...v0.24.16) (2026-08-18)


### Bug Fixes

* **ci:** adopt the apt-install composite that does not leak an apt-get ([#670](https://github.com/MustardSeedNetworks/stem/issues/670)) ([dfdf05c](https://github.com/MustardSeedNetworks/stem/commit/dfdf05cd644c6f168128dc65e7782d6c3d0d7f80))
* **ci:** reconcile releases that a flaky CI run skipped ([#669](https://github.com/MustardSeedNetworks/stem/issues/669)) ([18fcffa](https://github.com/MustardSeedNetworks/stem/commit/18fcffae93307efce792908df3b3d69a7b229f60))

## [0.24.15](https://github.com/MustardSeedNetworks/stem/compare/v0.24.14...v0.24.15) (2026-08-18)


### Code Refactoring

* **ui:** settle the status vocabulary and delete the dead card components ([#665](https://github.com/MustardSeedNetworks/stem/issues/665)) ([697de61](https://github.com/MustardSeedNetworks/stem/commit/697de61cc6ef1df62c04fb075718bf1efa37c4be))

## [0.24.14](https://github.com/MustardSeedNetworks/stem/compare/v0.24.13...v0.24.14) (2026-08-18)


### Features

* **ui:** give History the List + detail archetype and retire its drawer ([#659](https://github.com/MustardSeedNetworks/stem/issues/659)) ([1ee7fca](https://github.com/MustardSeedNetworks/stem/commit/1ee7fcac7cb011665a73708a51a045cd5a94d9a6))

## [0.24.13](https://github.com/MustardSeedNetworks/stem/compare/v0.24.12...v0.24.13) (2026-08-17)


### Documentation

* drop Lighthouse from the CI job reference ([#651](https://github.com/MustardSeedNetworks/stem/issues/651)) ([69634a1](https://github.com/MustardSeedNetworks/stem/commit/69634a1b30f5667285ab16b1577a5daa6a471d4c)), closes [#634](https://github.com/MustardSeedNetworks/stem/issues/634)


### Continuous Integration

* make CI conformance a blocking gate ([#648](https://github.com/MustardSeedNetworks/stem/issues/648)) ([50054f3](https://github.com/MustardSeedNetworks/stem/commit/50054f3bcac4f8eab92ca2493ffaba7f8c713780))


### Miscellaneous

* **deps:** lock file maintenance ([#646](https://github.com/MustardSeedNetworks/stem/issues/646)) ([d280379](https://github.com/MustardSeedNetworks/stem/commit/d280379a3eb800fe63aeefc5b7cb221f32da5e35))

## [0.24.12](https://github.com/MustardSeedNetworks/stem/compare/v0.24.11...v0.24.12) (2026-08-17)


### Bug Fixes

* load the module catalogue from /api/v1/modules ([#643](https://github.com/MustardSeedNetworks/stem/issues/643)) ([74815cd](https://github.com/MustardSeedNetworks/stem/commit/74815cd9186a681d7160d0e96be6983f6762e5ee))


### Tests

* **e2e:** assert the RoleGuard contract and cover the RFC 2544 run journey ([#637](https://github.com/MustardSeedNetworks/stem/issues/637)) ([33a2fb8](https://github.com/MustardSeedNetworks/stem/commit/33a2fb8dcf497833689a8e9d73a8c6fd7c3bfd5c))


### Continuous Integration

* drop Lighthouse ([#635](https://github.com/MustardSeedNetworks/stem/issues/635)) ([05ec9c6](https://github.com/MustardSeedNetworks/stem/commit/05ec9c6ce3489810b27744e647b55ae0aad3bb81))


### Miscellaneous

* **deps:** update module github.com/google/go-licenses to v2 ([#633](https://github.com/MustardSeedNetworks/stem/issues/633)) ([733f748](https://github.com/MustardSeedNetworks/stem/commit/733f748add17b65dfc58dc323ca911b28c678ce6))

## [0.24.11](https://github.com/MustardSeedNetworks/stem/compare/v0.24.10...v0.24.11) (2026-08-16)


### Bug Fixes

* **ci:** give markdown lint a base ref in the merge queue ([#623](https://github.com/MustardSeedNetworks/stem/issues/623)) ([edb052a](https://github.com/MustardSeedNetworks/stem/commit/edb052acdaee2c2a180301fd0597000179ca2b43))


### Continuous Integration

* stop lint truncating its own findings ([#628](https://github.com/MustardSeedNetworks/stem/issues/628)) ([167691c](https://github.com/MustardSeedNetworks/stem/commit/167691c8eec50a4f2a0d9ad46bc43cfab5addbb0))


### Miscellaneous

* enforce revive doc-comment rules and document all exported symbols ([#625](https://github.com/MustardSeedNetworks/stem/issues/625)) ([50f1684](https://github.com/MustardSeedNetworks/stem/commit/50f1684e9b1ef206f0236c59bf5e4db26b5df0ab))

## [0.24.10](https://github.com/MustardSeedNetworks/stem/compare/v0.24.9...v0.24.10) (2026-08-16)


### Bug Fixes

* **ci:** upload backend coverage with the correct input name ([#618](https://github.com/MustardSeedNetworks/stem/issues/618)) ([12b1850](https://github.com/MustardSeedNetworks/stem/commit/12b1850b1abff01cd4c2b7841bdb014b3f56db86))
* **release:** generate SBOMs for .deb and .rpm ([#616](https://github.com/MustardSeedNetworks/stem/issues/616)) ([bca747a](https://github.com/MustardSeedNetworks/stem/commit/bca747a36becf696f5605b1e0d0b43b8a9bd917d))


### Continuous Integration

* make required checks report on merge_group ([#621](https://github.com/MustardSeedNetworks/stem/issues/621)) ([0290990](https://github.com/MustardSeedNetworks/stem/commit/0290990e5096f5f43b84d6235fd3933c22a9b17c))
* stop PRs writing their own cache copies ([#614](https://github.com/MustardSeedNetworks/stem/issues/614)) ([097df2a](https://github.com/MustardSeedNetworks/stem/commit/097df2adbfbbf0d2da52bac72cc13c07c6f7eafe))

## [0.24.9](https://github.com/MustardSeedNetworks/stem/compare/v0.24.8...v0.24.9) (2026-08-16)


### Continuous Integration

* declare which jobs deliberately do not gate a merge ([#612](https://github.com/MustardSeedNetworks/stem/issues/612)) ([f806990](https://github.com/MustardSeedNetworks/stem/commit/f8069905eefe19d35198bc8eac406f1e917cea74))


### Miscellaneous

* **ci:** adopt shared apt-install composite from MustardSeedNetworks/.github ([#610](https://github.com/MustardSeedNetworks/stem/issues/610)) ([a1bcc05](https://github.com/MustardSeedNetworks/stem/commit/a1bcc05f468327441c250b10dfb2ebdeb3559081))
* **ci:** consolidate apt-install retry blocks and right-size CI settings ([#604](https://github.com/MustardSeedNetworks/stem/issues/604)) ([2d28ac3](https://github.com/MustardSeedNetworks/stem/commit/2d28ac3ae95f1b0e29e8a91802d17ec9f5bc0332))
* **deps:** update module golang.org/x/vuln/cmd/govulncheck to v1.7.0 ([#608](https://github.com/MustardSeedNetworks/stem/issues/608)) ([4483c5b](https://github.com/MustardSeedNetworks/stem/commit/4483c5b4ae01295df8d9542ea763af84c50c123e))
* **release:** drop the no-op trigger-release job ([#607](https://github.com/MustardSeedNetworks/stem/issues/607)) ([ce73dc4](https://github.com/MustardSeedNetworks/stem/commit/ce73dc4d47efe9fc9b4720bf6b909ce679251b54))

## [0.24.8](https://github.com/MustardSeedNetworks/stem/compare/v0.24.7...v0.24.8) (2026-08-16)


### Bug Fixes

* **ci:** bound apt waits in Playwright OS-deps step ([#597](https://github.com/MustardSeedNetworks/stem/issues/597)) ([8c4732e](https://github.com/MustardSeedNetworks/stem/commit/8c4732ef00dc761fafbd5ab4b086e47dfa32d2a6))
* **ci:** bound apt waits in remaining install steps ([#602](https://github.com/MustardSeedNetworks/stem/issues/602)) ([46517ad](https://github.com/MustardSeedNetworks/stem/commit/46517ad9294426b2313e24fdbda815fce8e620aa))

## [0.24.7](https://github.com/MustardSeedNetworks/stem/compare/v0.24.6...v0.24.7) (2026-08-15)


### Bug Fixes

* **build:** point build:analyze at tsc ([#590](https://github.com/MustardSeedNetworks/stem/issues/590)) ([a3e06fa](https://github.com/MustardSeedNetworks/stem/commit/a3e06fa5a9507ff72e4c48ef62f5789e9f642113))
* **ci:** exempt bot PRs from the required PR-body check ([#578](https://github.com/MustardSeedNetworks/stem/issues/578)) ([ee97c4f](https://github.com/MustardSeedNetworks/stem/commit/ee97c4f5a48c20c2b5ef6f6280783c5c7fb63c43))
* **release:** stop requesting an App permission that is not granted ([#593](https://github.com/MustardSeedNetworks/stem/issues/593)) ([ca85e81](https://github.com/MustardSeedNetworks/stem/commit/ca85e81ed2f0a1ec6ce4eda3ffa6bee59b9ee724))


### Continuous Integration

* add missing gates, timeouts, and workflow linting ([#571](https://github.com/MustardSeedNetworks/stem/issues/571)) ([0680801](https://github.com/MustardSeedNetworks/stem/commit/0680801a04f89c9d501d01cafc9005528157eec5))
* build UI once and share via artifact, cache Playwright browsers ([#574](https://github.com/MustardSeedNetworks/stem/issues/574)) ([1ad21da](https://github.com/MustardSeedNetworks/stem/commit/1ad21da96add7b5356c3ab232b5a05593e90c914))
* pin Node via the setup-node composite everywhere ([#576](https://github.com/MustardSeedNetworks/stem/issues/576)) ([fc920e5](https://github.com/MustardSeedNetworks/stem/commit/fc920e5c1c17622c21c6f5eb8817243fc8d19b9f))
* scope workflow permissions to jobs and narrow the release-please App token ([#573](https://github.com/MustardSeedNetworks/stem/issues/573)) ([9e37680](https://github.com/MustardSeedNetworks/stem/commit/9e376803d2dabe280926e94a40978316ea0dc26b))


### Miscellaneous

* **deps:** adopt TypeScript 7 and refresh the release container ([#589](https://github.com/MustardSeedNetworks/stem/issues/589)) ([d4157c3](https://github.com/MustardSeedNetworks/stem/commit/d4157c3a07e62444d9df0dfd46d4598b571e35c8))
* **deps:** bump remaining outdated deps to latest majors ([#591](https://github.com/MustardSeedNetworks/stem/issues/591)) ([af51c14](https://github.com/MustardSeedNetworks/stem/commit/af51c14afe03fd66dcedebb6612674b4000f2701))
* **deps:** lock file maintenance ([#586](https://github.com/MustardSeedNetworks/stem/issues/586)) ([1513e21](https://github.com/MustardSeedNetworks/stem/commit/1513e21736276c742aedebbfd40a81a1428a90d4))
* **deps:** lock file maintenance ([#587](https://github.com/MustardSeedNetworks/stem/issues/587)) ([56fc492](https://github.com/MustardSeedNetworks/stem/commit/56fc492115f17fafc1eaf4fe9eb6300b7e47eed9))

## [0.24.6](https://github.com/MustardSeedNetworks/stem/compare/v0.24.5...v0.24.6) (2026-08-14)


### Bug Fixes

* **reflector:** eliminate idle CPU spin ([#566](https://github.com/MustardSeedNetworks/stem/issues/566)) ([a9a8cef](https://github.com/MustardSeedNetworks/stem/commit/a9a8cef7ce6b59b803951d7481e03a23859dfa12))

## [0.24.5](https://github.com/MustardSeedNetworks/stem/compare/v0.24.4...v0.24.5) (2026-08-14)


### Continuous Integration

* **lint:** enforce full-tree Go lint ([#565](https://github.com/MustardSeedNetworks/stem/issues/565)) ([5b9348a](https://github.com/MustardSeedNetworks/stem/commit/5b9348ad725d9f3518e4b48615b16b831a910858))


### Miscellaneous

* refresh toolchain and frontend dependencies ([#563](https://github.com/MustardSeedNetworks/stem/issues/563)) ([46503a1](https://github.com/MustardSeedNetworks/stem/commit/46503a1e125e793706c1676689707b00e8711224))

## [0.24.4](https://github.com/MustardSeedNetworks/stem/compare/v0.24.3...v0.24.4) (2026-08-14)


### Bug Fixes

* **release:** restore Stem manifest mode ([#561](https://github.com/MustardSeedNetworks/stem/issues/561)) ([1bb40ab](https://github.com/MustardSeedNetworks/stem/commit/1bb40abd856e87b12e3edd31e12f7efccf39a43f))

## [0.24.3](https://github.com/MustardSeedNetworks/stem/compare/v0.24.2...v0.24.3) (2026-08-14)


### Bug Fixes

* **release:** synchronize Stem version metadata ([#559](https://github.com/MustardSeedNetworks/stem/issues/559)) ([4d30771](https://github.com/MustardSeedNetworks/stem/commit/4d30771ef27e79428f46eab52cde74ef0e600dcc))
* **security:** bump Go to 1.26.6 for five reachable stdlib CVEs ([#558](https://github.com/MustardSeedNetworks/stem/issues/558)) ([086b420](https://github.com/MustardSeedNetworks/stem/commit/086b4202b623f57e3d28c134f3f7e5391abdd071))

## [0.24.2](https://github.com/MustardSeedNetworks/stem/compare/v0.24.1...v0.24.2) (2026-08-03)


### Bug Fixes

* **release:** publish native Linux reflector ([#551](https://github.com/MustardSeedNetworks/stem/issues/551)) ([f9ea8f0](https://github.com/MustardSeedNetworks/stem/commit/f9ea8f0b2bd132ece9b3ebacd0e8134f5c34b358))

## [0.24.1](https://github.com/MustardSeedNetworks/stem/compare/v0.24.0...v0.24.1) (2026-07-30)


### Bug Fixes

* **reflector:** harden NetAlly compatibility and packet path ([#547](https://github.com/MustardSeedNetworks/stem/issues/547)) ([94476dd](https://github.com/MustardSeedNetworks/stem/commit/94476dd2473b985268d02e351edbb136c749f920))

## [0.24.0](https://github.com/MustardSeedNetworks/stem/compare/v0.23.0...v0.24.0) (2026-07-10)


### ⚠ BREAKING CHANGES

* **i18n:** Translation keys changed from flat strings to nested objects

### Features

* **a11y:** axe-core test harness for the Button primitives ([#370](https://github.com/MustardSeedNetworks/stem/issues/370)) ([991c92f](https://github.com/MustardSeedNetworks/stem/commit/991c92f9fbf572a6d2278e1315a3995f0a1cb29b))
* achieve 100% config parity between CLI, TUI, and WebUI ([e42fe2a](https://github.com/MustardSeedNetworks/stem/commit/e42fe2af1ba9702002c3c10b87f1f712959272b3))
* add _project_specs session management structure ([b8f3373](https://github.com/MustardSeedNetworks/stem/commit/b8f3373d68c4d2ad03c7a572a73a8658641b5c2e))
* add Cloud Native Buildpacks support ([1ffde0f](https://github.com/MustardSeedNetworks/stem/commit/1ffde0f9b0b61a08f65f8880b841126e3605f998))
* add lighthouse, i18n validation, and package targets ([3043e6b](https://github.com/MustardSeedNetworks/stem/commit/3043e6b086fc6a28b9bf2da5fd6ec5621c38753d))
* add packaging infrastructure (DEB, RPM, PKG) ([47f016c](https://github.com/MustardSeedNetworks/stem/commit/47f016cba316dd111ff8becaf2c2818591600023))
* add Phase 2-5 production readiness improvements ([eaab585](https://github.com/MustardSeedNetworks/stem/commit/eaab58515a819e6183ae6034d25320f76b631e8a))
* add Phase 3 documentation and i18n support ([6a69e5b](https://github.com/MustardSeedNetworks/stem/commit/6a69e5b42a61f1a54ed12b57e2c02206eedfc9f9))
* add Phase 3 operational readiness improvements ([ac2533b](https://github.com/MustardSeedNetworks/stem/commit/ac2533b376a6f87eab42804b614fa8000ab35a41))
* add production readiness features and WebUI improvements ([366865d](https://github.com/MustardSeedNetworks/stem/commit/366865d80c8e56d2400fd8e557b4168320a67862))
* add test parallelization, build profiles, and iperf3 bundling ([f42bf7a](https://github.com/MustardSeedNetworks/stem/commit/f42bf7a63b3db4744dc33ac74257bb407ff42ace))
* add tests/integration/ directory ([13b6e8d](https://github.com/MustardSeedNetworks/stem/commit/13b6e8d6c98486e2d9582c78aab9cb5d733f7798))
* add websocket streaming and api auth ([69c569b](https://github.com/MustardSeedNetworks/stem/commit/69c569bc61924bcd26a9d9adbda05f0501d05b26))
* **api:** add go-playground/validator + tags on hot DTOs ([#294](https://github.com/MustardSeedNetworks/stem/issues/294)) ([95236b5](https://github.com/MustardSeedNetworks/stem/commit/95236b564fb25312a433fef35b3f6a453d469e33))
* **api:** capability registry for declarative route policy (register) ([#401](https://github.com/MustardSeedNetworks/stem/issues/401)) ([55ae19a](https://github.com/MustardSeedNetworks/stem/commit/55ae19ab9578eaadcbd6fc9f8346a25982e48ffd))
* **api:** complete frontend-to-backend config plumbing ([7b8b2bc](https://github.com/MustardSeedNetworks/stem/commit/7b8b2bc62750e451319313a6f0cd0c9486c65ce6))
* **api:** make request body-size limit declarative in the route registry ([#415](https://github.com/MustardSeedNetworks/stem/issues/415)) ([1aa020e](https://github.com/MustardSeedNetworks/stem/commit/1aa020e17072d28c11b4fe8d52a3c693440869cc))
* **api:** port invopop/jsonschema generator from NIAC ([#297](https://github.com/MustardSeedNetworks/stem/issues/297)) ([d489eef](https://github.com/MustardSeedNetworks/stem/commit/d489eef332981b2b18ecdf2b30afd50385ebb4d4)), closes [#269](https://github.com/MustardSeedNetworks/stem/issues/269)
* **api:** port seed's strict JSON decode helpers ([#320](https://github.com/MustardSeedNetworks/stem/issues/320)) ([#322](https://github.com/MustardSeedNetworks/stem/issues/322)) ([9499f86](https://github.com/MustardSeedNetworks/stem/commit/9499f86612c168fad10c4110c581f4bd28415abf))
* **api:** stream live test progress + reflector stats + mode broadcasts via SSE ([#302](https://github.com/MustardSeedNetworks/stem/issues/302)) ([6dd72ff](https://github.com/MustardSeedNetworks/stem/commit/6dd72ff2b97c05181188f35daac29cfa1c144008)), closes [#296](https://github.com/MustardSeedNetworks/stem/issues/296)
* **auth:** add ACME/Let's Encrypt, OAuth SSO, and UserStore from Seed ([966fd91](https://github.com/MustardSeedNetworks/stem/commit/966fd914759f63aa63e35dca4751d6d05fc15e59))
* **auth:** argon2id password hashing + zxcvbn strength + hibp breach check ([#233](https://github.com/MustardSeedNetworks/stem/issues/233)) ([4d85f83](https://github.com/MustardSeedNetworks/stem/commit/4d85f83a626c25b07ae683365f98a0672c8957f8))
* **auth:** TOTP MFA + WebAuthn passkeys (Wave 3) ([#234](https://github.com/MustardSeedNetworks/stem/issues/234)) ([91fcfac](https://github.com/MustardSeedNetworks/stem/commit/91fcfacfdeebe2eadc81579cc0cf8ce7980991e9))
* **ci:** add frontend artifact sharing and todo tracker ([2ddbf1a](https://github.com/MustardSeedNetworks/stem/commit/2ddbf1aa6f708555cdc7f358d249a7e95f28cf7e))
* **ci:** Add provenance_only mode for SLSA backfill ([#75](https://github.com/MustardSeedNetworks/stem/issues/75)) ([#226](https://github.com/MustardSeedNetworks/stem/issues/226)) ([04af510](https://github.com/MustardSeedNetworks/stem/commit/04af510af5e4cd95b610e17c3179769fdaa18a53))
* **ci:** add unsafe logging pattern detection ([43ccf06](https://github.com/MustardSeedNetworks/stem/commit/43ccf064b1f34afe0a52fe760cd226b66e61f833))
* **ci:** pin actions to v6 and enhance security scanning ([488132b](https://github.com/MustardSeedNetworks/stem/commit/488132be2ef261612801b6cd8632a5bc7bcdccfe))
* **cli:** help entries for tui/list-tests/install-ca + completeness test ([#371](https://github.com/MustardSeedNetworks/stem/issues/371)) ([85d56a1](https://github.com/MustardSeedNetworks/stem/commit/85d56a1b00ff71e5693906eecca4bfb866414b52))
* close all UI parity gaps between CLI, TUI, and WebUI ([317803c](https://github.com/MustardSeedNetworks/stem/commit/317803c15d805df5b8ef77bd3282d8b3920e12b9))
* **config:** make biome.json significantly stricter ([4ce8338](https://github.com/MustardSeedNetworks/stem/commit/4ce83380ffb21223cc439a067ddd6237466e9b62))
* configure C23 linting and formatting (NOT C++) ([c0337e4](https://github.com/MustardSeedNetworks/stem/commit/c0337e4c4d8de5ffc3f12ed041d364587844d689))
* **database:** add SQLite database layer with repositories ([311952f](https://github.com/MustardSeedNetworks/stem/commit/311952f287e945427b15d0cf0b16c6bb38f69b40))
* **forms:** adopt react-hook-form + valibot resolver, Y.1564 pilot ([#325](https://github.com/MustardSeedNetworks/stem/issues/325)) ([#328](https://github.com/MustardSeedNetworks/stem/issues/328)) ([bf7937a](https://github.com/MustardSeedNetworks/stem/commit/bf7937aa0dfa062469e7ace706c3dbc2254c944c))
* **forms:** adopt react-hook-form for MFA setup + disable ([#325](https://github.com/MustardSeedNetworks/stem/issues/325)) ([#331](https://github.com/MustardSeedNetworks/stem/issues/331)) ([92cffef](https://github.com/MustardSeedNetworks/stem/commit/92cffef7240aad661ece2130fe8006f9670cab40))
* **forms:** finish react-hook-form rollout — App.tsx auth + Recovery + Setup ([#332](https://github.com/MustardSeedNetworks/stem/issues/332)) ([#333](https://github.com/MustardSeedNetworks/stem/issues/333)) ([2afb218](https://github.com/MustardSeedNetworks/stem/commit/2afb218a9a40e030cf89dd3c3b2b8f40d84ff1f0))
* **forms:** sweep 6 remaining ConfigForms onto react-hook-form ([#325](https://github.com/MustardSeedNetworks/stem/issues/325)) ([#330](https://github.com/MustardSeedNetworks/stem/issues/330)) ([224b39d](https://github.com/MustardSeedNetworks/stem/commit/224b39d5d5e4d7f873bdce2162db0502ee16e2e7))
* Graceful port fallback when canonical port is in use ([#69](https://github.com/MustardSeedNetworks/stem/issues/69)) ([#222](https://github.com/MustardSeedNetworks/stem/issues/222)) ([750704b](https://github.com/MustardSeedNetworks/stem/commit/750704b766b6e3d46be02de5628593196c0dacec))
* **help:** surface version in HelpDrawer header (in-app About) ([#372](https://github.com/MustardSeedNetworks/stem/issues/372)) ([86b76b5](https://github.com/MustardSeedNetworks/stem/commit/86b76b5669d022b8dfe95a087d19421f727312f5))
* **i18n:** add errors.license.* keys for tier-gating UI ([#313](https://github.com/MustardSeedNetworks/stem/issues/313)) ([0e406de](https://github.com/MustardSeedNetworks/stem/commit/0e406de96680b32f3dcdf54a794d9331ec8b47cd))
* **i18n:** add per-repo dynamic-prefixes allowlist for check-keys.py ([#335](https://github.com/MustardSeedNetworks/stem/issues/335)) ([cd6a793](https://github.com/MustardSeedNetworks/stem/commit/cd6a793e5faf13b5d4efc93d8c2b94de8564c9f5))
* **i18n:** add TypeScript type safety for translations ([0720b05](https://github.com/MustardSeedNetworks/stem/commit/0720b05f00d9338376d672554b2ee97578ce15fa))
* **i18n:** add useLocale hook + migrate HelpDrawer plurals ([#324](https://github.com/MustardSeedNetworks/stem/issues/324)) ([771a07c](https://github.com/MustardSeedNetworks/stem/commit/771a07c091b79223bef45d00b0987ec4ff8c394b))
* **i18n:** en/es key parity + DNT compliance test (stem) ([#373](https://github.com/MustardSeedNetworks/stem/issues/373)) ([f36d954](https://github.com/MustardSeedNetworks/stem/commit/f36d95410515398467e17f9d72c23bb5b2bde15b))
* **i18n:** expand settings translations for 95%+ coverage ([#132](https://github.com/MustardSeedNetworks/stem/issues/132)) ([316aa7e](https://github.com/MustardSeedNetworks/stem/commit/316aa7e5d9db7a6b228651ef14e608c18a6880a2))
* **i18n:** extract ModuleCard a11y strings to locale keys ([#319](https://github.com/MustardSeedNetworks/stem/issues/319)) ([56eacd5](https://github.com/MustardSeedNetworks/stem/commit/56eacd59917218651c9d179067a7b2709ea2d3ee))
* **i18n:** port check-keys.py + add phase 6 unit tests ([#327](https://github.com/MustardSeedNetworks/stem/issues/327)) ([85a3382](https://github.com/MustardSeedNetworks/stem/commit/85a3382a3597b893223fe9e0461a740919046fe8))
* **i18n:** unified frontend/backend i18n with JSON single source of truth ([40a74d0](https://github.com/MustardSeedNetworks/stem/commit/40a74d0334b7859804e58f506336933a4703f688))
* implement dataplane-backed certification and measurement tests ([d01e4bd](https://github.com/MustardSeedNetworks/stem/commit/d01e4bdb022a7faa7ea15f6f586a71d14d536e68))
* implement versioning and CI/CD infrastructure ([e72eafb](https://github.com/MustardSeedNetworks/stem/commit/e72eafb72dd4a9f3aa54b64e83a3063ef67ea9f4))
* **license:** replace forgeable rotor cipher with Ed25519-signed tokens ([#409](https://github.com/MustardSeedNetworks/stem/issues/409)) ([b78e407](https://github.com/MustardSeedNetworks/stem/commit/b78e407a5499f0398d92c32de03ef0f5ae5a44f7))
* **make:** add capability-aware dev-run target ([#197](https://github.com/MustardSeedNetworks/stem/issues/197)) ([ba3f344](https://github.com/MustardSeedNetworks/stem/commit/ba3f344711064fe12a8dd5e21d0aa2aeca385eb6))
* **makefile:** add deployment automation targets ([204f80c](https://github.com/MustardSeedNetworks/stem/commit/204f80c7af585f0e8e161d00dd632bfb621397f2))
* **makefile:** add developer experience enhancements ([726f0fb](https://github.com/MustardSeedNetworks/stem/commit/726f0fb4d0b36c502774d61534b1d6f593e61a56))
* **makefile:** add testing and quality enhancements ([b76708f](https://github.com/MustardSeedNetworks/stem/commit/b76708f1fa2205abc6c8fdedfc815704810df47e))
* **modules:** add 6-module architecture with Reflector separation ([5f7cd6f](https://github.com/MustardSeedNetworks/stem/commit/5f7cd6fc6c80e04006560b79a46af4ceb4930fd8))
* **platform:** add platform detection with improved error messages ([#56](https://github.com/MustardSeedNetworks/stem/issues/56)) ([8187ce7](https://github.com/MustardSeedNetworks/stem/commit/8187ce7b6ce2a7fb21186b0acbbfd4447f0c99d3))
* product favicons + drop per-file copyright headers (SPDX for Go) ([#198](https://github.com/MustardSeedNetworks/stem/issues/198)) ([faef765](https://github.com/MustardSeedNetworks/stem/commit/faef765944195980af4c398dea22541cc0a0aedf))
* **security:** add CSRF protection, setup wizard, and password recovery ([2769f21](https://github.com/MustardSeedNetworks/stem/commit/2769f2118fc37b6b82c72762309beac3e61cac07))
* **security:** add RFC 1918 CORS validation and fix CSP ([71f6da4](https://github.com/MustardSeedNetworks/stem/commit/71f6da4c15b026bfb61c2a852de68bf2ebf89375))
* **stories:** Primitive Storybook coverage + biome pin (Wave 5 / [#236](https://github.com/MustardSeedNetworks/stem/issues/236)) ([#241](https://github.com/MustardSeedNetworks/stem/issues/241)) ([b26dc80](https://github.com/MustardSeedNetworks/stem/commit/b26dc804f04768ca20d85a5515d5f79d971fd308))
* **storybook:** add Storybook 10.x with component stories ([#131](https://github.com/MustardSeedNetworks/stem/issues/131)) ([c5fff23](https://github.com/MustardSeedNetworks/stem/commit/c5fff239251b987af5266ef0434982a9e3e26f57))
* **theme:** add themeTypography barrel module (Phase 3) ([0f69005](https://github.com/MustardSeedNetworks/stem/commit/0f690053c698696fe7bfc860b4b7690c4fcf5c1f))
* **theme:** adopt botanical-earth surface palette (Phase 4) ([d82ae9d](https://github.com/MustardSeedNetworks/stem/commit/d82ae9d29a1f28b8d56dac4fc38746f9fae43549))
* **theme:** Apply 2026-05-22 brand audit — Stem becomes blue ([24576de](https://github.com/MustardSeedNetworks/stem/commit/24576de60478f062cd23430bfe21c18848d3ec91))
* **theme:** fix button contrast against constant brand anchor (Phase 7) ([901eb9b](https://github.com/MustardSeedNetworks/stem/commit/901eb9b04bb4797ddf9c96771102ace018b0505b))
* **theme:** identity shift — Stem becomes blue (Phase 5) ([0475681](https://github.com/MustardSeedNetworks/stem/commit/04756815530f0854c8a580003ce06c7ab33ac28a))
* **theme:** self-host Inter + JetBrains Mono via [@fontsource-variable](https://github.com/fontsource-variable) (Phase 2) ([78459f0](https://github.com/MustardSeedNetworks/stem/commit/78459f0e1eb58b146c4fb284dc66f23e246eb562))
* **theme:** swap status palette to canonical brand-tied anchors (Phase 1) ([40e298c](https://github.com/MustardSeedNetworks/stem/commit/40e298c63daa676d2c3d8b66b070d6e0dd8c9d48))
* tls by default + canonical port 8444 + http redirector + csrf fail-closed ([#232](https://github.com/MustardSeedNetworks/stem/issues/232)) ([406bc43](https://github.com/MustardSeedNetworks/stem/commit/406bc43d68675aa71b0828ec029523c385abe19e))
* **tui:** add Reflector TUI filter profiles and keyboard shortcuts ([4448f8c](https://github.com/MustardSeedNetworks/stem/commit/4448f8cec06153c03457cc50712d7931902acaf8)), closes [#82](https://github.com/MustardSeedNetworks/stem/issues/82)
* **types:** add profile types aligned with Seed patterns ([b9f2f59](https://github.com/MustardSeedNetworks/stem/commit/b9f2f599984ee0c4aab686512b8ee9b5881b4360))
* **ui,api:** Reflector platform-guard + E2E cleanup of imaginary-UI specs ([#70](https://github.com/MustardSeedNetworks/stem/issues/70) / [#64](https://github.com/MustardSeedNetworks/stem/issues/64)) ([#224](https://github.com/MustardSeedNetworks/stem/issues/224)) ([d765f62](https://github.com/MustardSeedNetworks/stem/commit/d765f6224a2e0e302b579a71b19b94a70621c6e3))
* **ui,api:** Wire RoleChip to backend mode-switch endpoint ([#74](https://github.com/MustardSeedNetworks/stem/issues/74)) ([#225](https://github.com/MustardSeedNetworks/stem/issues/225)) ([cf69a9d](https://github.com/MustardSeedNetworks/stem/commit/cf69a9d38feba0b8add742e8a808885dfa41f5e0))
* **ui:** add ARIA labels for accessibility ([#111](https://github.com/MustardSeedNetworks/stem/issues/111)) ([2610fdb](https://github.com/MustardSeedNetworks/stem/commit/2610fdba9f1446e4d1a1756a9f29d99a4c587d58))
* **ui:** add canonical help-drawer testids (Phase 3b) ([#354](https://github.com/MustardSeedNetworks/stem/issues/354)) ([f2a1518](https://github.com/MustardSeedNetworks/stem/commit/f2a15185740909e27b53e8b7bcb3ce851df9775f))
* **ui:** add focus traps to modals for accessibility ([#110](https://github.com/MustardSeedNetworks/stem/issues/110)) ([05810e6](https://github.com/MustardSeedNetworks/stem/commit/05810e683173e3646d5ecf16a56c9e4b86875135))
* **ui:** add ModuleCard component with per-test results display ([c61697a](https://github.com/MustardSeedNetworks/stem/commit/c61697a6baa43e48923f3a6ff3057e81c9f17e92))
* **ui:** add profile store, i18n test sections, and more stories ([8336c50](https://github.com/MustardSeedNetworks/stem/commit/8336c507599ba66166a9a34da916e3693f8ec59b))
* **ui:** add React Error Boundary for crash recovery ([#109](https://github.com/MustardSeedNetworks/stem/issues/109)) ([efbaf2a](https://github.com/MustardSeedNetworks/stem/commit/efbaf2a5a024ce77e7940d6d8a8e546bd5865061))
* **ui:** add React Query + migrate the interfaces read (W5.2a) ([#431](https://github.com/MustardSeedNetworks/stem/issues/431)) ([12e073c](https://github.com/MustardSeedNetworks/stem/commit/12e073ccda2ebe9a54afb2a4a75be22f39d7e3e6))
* **ui:** add types/generated directory for backend types ([18feccc](https://github.com/MustardSeedNetworks/stem/commit/18fecccc88642819c92f73c3c95980ff67dbad6a))
* **ui:** canonical shell — modernize Sidebar + PageHeader (Phase 1) ([#339](https://github.com/MustardSeedNetworks/stem/issues/339)) ([3983689](https://github.com/MustardSeedNetworks/stem/commit/39836892a591fd847c615df8616a181fb22ddd6c))
* **ui:** comprehensive tooltip parity — add ~42 tooltips for icon-only buttons + complex actions ([5a9ef39](https://github.com/MustardSeedNetworks/stem/commit/5a9ef39aa0482871c77bd3cdecb612cb6d81927e))
* **ui:** converge settings drawer shell — a11y + testids (Phase 3c) ([#353](https://github.com/MustardSeedNetworks/stem/issues/353)) ([6138e4b](https://github.com/MustardSeedNetworks/stem/commit/6138e4b372d015c29400a701c974858d16456ef8))
* **ui:** expand UI primitive barrel exports (Wave 5 / [#236](https://github.com/MustardSeedNetworks/stem/issues/236)) ([#240](https://github.com/MustardSeedNetworks/stem/issues/240)) ([798772b](https://github.com/MustardSeedNetworks/stem/commit/798772b96fa9c2d954d1eac2982070d2f4123df1))
* **ui:** extract auth to auth-store + harden authFetch (W5.3) ([#434](https://github.com/MustardSeedNetworks/stem/issues/434)) ([7075ea6](https://github.com/MustardSeedNetworks/stem/commit/7075ea670dd28b8b0b7fe865e13d17fb61005ae6))
* **ui:** Flat sidebar + header role-chip + slimmed Settings + valid-interface filter ([#210](https://github.com/MustardSeedNetworks/stem/issues/210)) ([1cb58bd](https://github.com/MustardSeedNetworks/stem/commit/1cb58bd04693f1cd72597a3a1a868ecd504c8e19))
* **ui:** generate TypeScript types from JSON Schemas ([#299](https://github.com/MustardSeedNetworks/stem/issues/299)) ([a4ea7d5](https://github.com/MustardSeedNetworks/stem/commit/a4ea7d56096ccbca464c31c942ec08b53ad2b8d0))
* **ui:** harden RoleContext with valibot schemas ([#295](https://github.com/MustardSeedNetworks/stem/issues/295)) ([ef93f25](https://github.com/MustardSeedNetworks/stem/commit/ef93f251f5a0dbd3dc0028f372b33412f5ef956a)), closes [#272](https://github.com/MustardSeedNetworks/stem/issues/272)
* **ui:** harmonize Card system with Seed patterns ([e11f23c](https://github.com/MustardSeedNetworks/stem/commit/e11f23c709fc8d73cc04a542bc3e57f05d1e66b4))
* **ui:** harmonize RecoveryForm with Seed patterns ([ea6ef1f](https://github.com/MustardSeedNetworks/stem/commit/ea6ef1fe76ce3d637445a242689ab5157a8be021))
* **ui:** harmonize SetupWizard with Seed patterns ([a24ab49](https://github.com/MustardSeedNetworks/stem/commit/a24ab497fcf625d1bc983f5285f5ff4df0572268))
* **ui:** harmonize UI components with Seed patterns ([#122](https://github.com/MustardSeedNetworks/stem/issues/122)-[#129](https://github.com/MustardSeedNetworks/stem/issues/129)) ([76a357f](https://github.com/MustardSeedNetworks/stem/commit/76a357f226fa7e20926f5c5fb407aa4d9be5566b))
* **ui:** lift primitive kit, add command palette, polish dark mode ([#206](https://github.com/MustardSeedNetworks/stem/issues/206)) ([b4339de](https://github.com/MustardSeedNetworks/stem/commit/b4339dee8b13f0bdec1db10b30a4309b238cfe49))
* **ui:** migrate the stats poll to React Query (W5.2b) ([#432](https://github.com/MustardSeedNetworks/stem/issues/432)) ([4f17830](https://github.com/MustardSeedNetworks/stem/commit/4f17830bd0b99a95482915cf87657eb4aca8a707))
* **ui:** phase A router + sidebar architecture (multi-page) ([207129b](https://github.com/MustardSeedNetworks/stem/commit/207129b802ebe8212d281ad29033bc9f01647b1c))
* **ui:** port useTheme hook from seed for cross-repo parity ([a6d7494](https://github.com/MustardSeedNetworks/stem/commit/a6d74945029ed4a9efc69d68edac5a013e29b2dd))
* **ui:** require auth and add live stats ([46b01a7](https://github.com/MustardSeedNetworks/stem/commit/46b01a7b6ab006ed3dff4e302dd1353a6cf6f9e6))
* **web:** route test execution through module system ([b2b9d22](https://github.com/MustardSeedNetworks/stem/commit/b2b9d225543d18826f31e4bdf0356d24eb576ff7))


### Bug Fixes

* add missing braces and fix data race in test executor ([aaf8b42](https://github.com/MustardSeedNetworks/stem/commit/aaf8b4224dc37a21d6f65820beba01725a80c405))
* add missing help-content data file and @types/node dependency ([f0e3d12](https://github.com/MustardSeedNetworks/stem/commit/f0e3d1221823fda34a302b80608e493d2cd7d72c))
* address golangci-lint issues across codebase ([26075d0](https://github.com/MustardSeedNetworks/stem/commit/26075d0e234f02a1eb145c5a5999bf7d2c5d924f))
* address remaining code quality issues from Codex review ([cb1997a](https://github.com/MustardSeedNetworks/stem/commit/cb1997a4bf8d989d67826ca1cde1fb36e08e9fdf))
* align dataplane MEF results and docs ([7e7286a](https://github.com/MustardSeedNetworks/stem/commit/7e7286ab03261be83299961e3a26d2babec61da1))
* **api:** add SPA fallback for client-side routes ([#214](https://github.com/MustardSeedNetworks/stem/issues/214)) ([ae5a51a](https://github.com/MustardSeedNetworks/stem/commit/ae5a51aae68002b0b83f7f7624a2e423d765bef0))
* **api:** authenticate reflector config/stats + pin govulncheck ([#398](https://github.com/MustardSeedNetworks/stem/issues/398)) ([7d9a4e3](https://github.com/MustardSeedNetworks/stem/commit/7d9a4e31b7f2d3c6d60b9899c067da5aa7f803c8))
* **api:** make RFC1918 CORS reflection opt-in (STEM_CORS_ALLOW_PRIVATE) ([#399](https://github.com/MustardSeedNetworks/stem/issues/399)) ([554fc76](https://github.com/MustardSeedNetworks/stem/commit/554fc763e90b0d5b546e9e60ddf85e1c5a551259))
* **api:** update fs.Sub subdir to "ui" to match embed glob ([058d44f](https://github.com/MustardSeedNetworks/stem/commit/058d44fdf297cb15b689eb3c5329260b98526460))
* **auth:** remove t.Parallel from HIBP tests that mutate shared endpoint ([#315](https://github.com/MustardSeedNetworks/stem/issues/315)) ([08ef121](https://github.com/MustardSeedNetworks/stem/commit/08ef121f47546d52e846afb741e51f58ab32dee9))
* **auth:** Serialise HIBP test seams behind a sync.RWMutex ([#235](https://github.com/MustardSeedNetworks/stem/issues/235)) ([5f87f35](https://github.com/MustardSeedNetworks/stem/commit/5f87f35a7f7e5358056e0adc9d7c54470df49cc1))
* **build:** expose linux feature APIs for c23 ([ef93e2a](https://github.com/MustardSeedNetworks/stem/commit/ef93e2ad74b7080d8a30e0e334c776bb7e0593d6))
* **build:** fix packaging targets and add build-darwin/build-linux ([faefd65](https://github.com/MustardSeedNetworks/stem/commit/faefd652111c2467948a9042994b1dc5bcb6038f))
* **ci:** add target_tag input to SLSA backfill ([#75](https://github.com/MustardSeedNetworks/stem/issues/75) follow-up) ([#228](https://github.com/MustardSeedNetworks/stem/issues/228)) ([6e00400](https://github.com/MustardSeedNetworks/stem/commit/6e0040087d2fdf81baddff14d5f544e2158ffa52))
* **ci:** align container and license validation ([655c917](https://github.com/MustardSeedNetworks/stem/commit/655c9171e8194e45c76d2a499a07353c638942e7))
* **ci:** allow gitleaks to inspect pull requests ([cd5728a](https://github.com/MustardSeedNetworks/stem/commit/cd5728a6ccf84af1c460a518186e8df59f1c15cd))
* **ci:** allow MPL npm dependencies ([5b03f31](https://github.com/MustardSeedNetworks/stem/commit/5b03f3139d72c6a18b6dd8efe202221c9c07821f))
* **ci:** auto-trigger release-please on CI completion (was manual-only) ([5334db2](https://github.com/MustardSeedNetworks/stem/commit/5334db21fa76875e2a7ded4a24e14a8a52f31147))
* **ci:** build browser test server without cgo ([46d3a3b](https://github.com/MustardSeedNetworks/stem/commit/46d3a3ba31a1bdd77d1fbc434f42f6b9f4767242))
* **ci:** build stem native library with clang ([59f46a0](https://github.com/MustardSeedNetworks/stem/commit/59f46a0fa7d6bef2a24e6f5558b27fd03b2c15ca))
* **ci:** build stem native test dependencies ([dfb6d45](https://github.com/MustardSeedNetworks/stem/commit/dfb6d45d0128dfc2f31aa38347dd4fddeb0e2818))
* **ci:** bump Dockerfile go-build to golang:1.26-bookworm ([032a37e](https://github.com/MustardSeedNetworks/stem/commit/032a37e2d50e3d774469132756532ee783eaae38))
* **ci:** correct artifact path + Docker [@locales](https://github.com/locales) copy ([b4902e4](https://github.com/MustardSeedNetworks/stem/commit/b4902e4ac2ae194aa06925c48fab173c33f74804))
* **ci:** fetch full history for security scans ([655c135](https://github.com/MustardSeedNetworks/stem/commit/655c135c05b9d7c025cc1138bbd1f3826932acb9))
* **ci:** handle missing dataplane contexts ([8736134](https://github.com/MustardSeedNetworks/stem/commit/8736134b10b1a8a23a23d9b2007bad41ed7dac2f))
* **ci:** inject UIBuildHash ldflag (Universal Build Contract) ([#282](https://github.com/MustardSeedNetworks/stem/issues/282)) ([ca443be](https://github.com/MustardSeedNetworks/stem/commit/ca443be20f491f7dcb36785e4eb485248006c2f6))
* **ci:** keep stem analysis advisory ([74f779e](https://github.com/MustardSeedNetworks/stem/commit/74f779e0de00fa7bd4c2fef92f0bed0cce4347ac))
* **ci:** link native dataplane tests ([b6da226](https://github.com/MustardSeedNetworks/stem/commit/b6da22688638460abb5b2279024cfcf1b00793b8))
* **ci:** point Lighthouse at the real served URLs ([#65](https://github.com/MustardSeedNetworks/stem/issues/65)) ([#220](https://github.com/MustardSeedNetworks/stem/issues/220)) ([cde7653](https://github.com/MustardSeedNetworks/stem/commit/cde7653e76c771bcc8f497c0cba8cdd419f974ed))
* **ci:** race detector needs C dataplane deps + serialize SSE tests ([#199](https://github.com/MustardSeedNetworks/stem/issues/199)) ([34fad0d](https://github.com/MustardSeedNetworks/stem/commit/34fad0d5337e9b1dc03315599d39c7dd4087d483))
* **ci:** rename status import to statusColor to avoid noShadow lint ([da4d3d9](https://github.com/MustardSeedNetworks/stem/commit/da4d3d9de1535eb94d7c030e6352f5ce8c703c8d))
* **ci:** repair buildpacks project metadata ([cdcb63f](https://github.com/MustardSeedNetworks/stem/commit/cdcb63f4965cc080cae68daa7b9be0fd7d0033f0))
* **ci:** repair label sync workflow ([7acb464](https://github.com/MustardSeedNetworks/stem/commit/7acb4647a4eb80d138f01a10a5a3b113bebaae40))
* **ci:** report stem analyzer findings ([d726b50](https://github.com/MustardSeedNetworks/stem/commit/d726b501d973ee8fbf1bda2975d9ed13ff7feb48))
* **ci:** resolve stem workflow blockers ([314785d](https://github.com/MustardSeedNetworks/stem/commit/314785d6c3f3a0f763e3758b3ba64fffdddf50c5))
* **ci:** restore stem validation pipeline ([c1a26b2](https://github.com/MustardSeedNetworks/stem/commit/c1a26b20afce1f59e5a0b694d263d62860b1c41f))
* **ci:** run stub unit tests without race ([6272714](https://github.com/MustardSeedNetworks/stem/commit/62727147bada8993d1ce1682e64925c09aee02b6))
* **ci:** satisfy servicetest lint ([ec275df](https://github.com/MustardSeedNetworks/stem/commit/ec275df79aa63360ee069f492469d13c6633fc70))
* **ci:** scope stem container and license checks ([d267154](https://github.com/MustardSeedNetworks/stem/commit/d2671547ae280830d09777768d5635d58721dfd6))
* **ci:** scope stem e2e smoke suite ([4ce2153](https://github.com/MustardSeedNetworks/stem/commit/4ce2153966bff419ad4fb47f75edbd336db2c9a9))
* **ci:** skip stem docker publish without dockerfile ([a5a9deb](https://github.com/MustardSeedNetworks/stem/commit/a5a9debc00402ef97b0ce79d052038ee5fe5116b))
* **ci:** split native compile from unit tests ([f1f8c82](https://github.com/MustardSeedNetworks/stem/commit/f1f8c82c6be3026e969a8917cffc075841eafeba))
* **ci:** stabilize automated validation ([76209fa](https://github.com/MustardSeedNetworks/stem/commit/76209faef490df7baa09d161222ec7fc5da838e8))
* **ci:** stabilize stem browser smoke gate ([7dc7655](https://github.com/MustardSeedNetworks/stem/commit/7dc765542a92fcd6465aa1f483e19aadea440ab1))
* **ci:** start stem web server in browser jobs ([2c9f44b](https://github.com/MustardSeedNetworks/stem/commit/2c9f44b0c29dc60aaf97345a781a9748355defac))
* **ci:** suppress biome noBarrelFile on intentional theme barrel ([ee76bd3](https://github.com/MustardSeedNetworks/stem/commit/ee76bd3ac7de18181a02386e1d30f38f39078b38))
* **ci:** trigger CodeQL on PR + push + weekly schedule ([#293](https://github.com/MustardSeedNetworks/stem/issues/293)) ([736fed4](https://github.com/MustardSeedNetworks/stem/commit/736fed43badd1852109845ee1011f4b452f8f539))
* **ci:** unblock main — race in sse, lighthouse cert, e2e selectors ([#345](https://github.com/MustardSeedNetworks/stem/issues/345)) ([533f7f8](https://github.com/MustardSeedNetworks/stem/commit/533f7f8de044cbf88222ea006ee47057d664d092))
* **ci:** unblock stem main — PageHeader testid, E2E selector, robots.txt ([#347](https://github.com/MustardSeedNetworks/stem/issues/347)) ([6a5de95](https://github.com/MustardSeedNetworks/stem/commit/6a5de95ca0a18b1ea93be20e07cc09553b6b758f))
* **ci:** unescape apostrophe in target_tag description ([#229](https://github.com/MustardSeedNetworks/stem/issues/229)) ([e0c3d16](https://github.com/MustardSeedNetworks/stem/commit/e0c3d16120d2265e050a1e5c5c7cbc31be5bc5c0))
* **ci:** use compatible labeler action ([99c9c57](https://github.com/MustardSeedNetworks/stem/commit/99c9c57eab8ee28c0a69d6a1570046cd6b49c596))
* **ci:** use current intel macos release runner ([715b7bf](https://github.com/MustardSeedNetworks/stem/commit/715b7bf229e49ec2c98615f999065d63ff7e8613))
* **ci:** use go-version-file and fix c lint ([cf34ecb](https://github.com/MustardSeedNetworks/stem/commit/cf34ecb9bed85ac54440e0ce1729b4e7ec9c2b62))
* **ci:** use hosted node setup in container workflow ([9023b15](https://github.com/MustardSeedNetworks/stem/commit/9023b15e74f79c4d929145aaca4dd1067da8b718))
* **ci:** use labeler yaml format ([8d68517](https://github.com/MustardSeedNetworks/stem/commit/8d6851793528dd8862dd6c5bd9fde29866b485b2))
* **ci:** verify UIBuildHash embedded in built binary ([#286](https://github.com/MustardSeedNetworks/stem/issues/286)) ([b35a6f4](https://github.com/MustardSeedNetworks/stem/commit/b35a6f4d1383f31a41fe8510a8e64396a9cf310a))
* comprehensive code quality improvements ([4a25f5a](https://github.com/MustardSeedNetworks/stem/commit/4a25f5ae58a524193c38ecbe05cccacd0533f565))
* comprehensive lint, format, and test cleanup ([e26662a](https://github.com/MustardSeedNetworks/stem/commit/e26662aebd2813650911d2a7e2732d9eec0653b7))
* correct API paths and TLS config in smoke test ([25c7b10](https://github.com/MustardSeedNetworks/stem/commit/25c7b108da887532c720a7d35d88494fc2119456))
* **dataplane:** replace interface{} with typed ConfigUpdate struct ([8e2ee57](https://github.com/MustardSeedNetworks/stem/commit/8e2ee57f2de4712be42ebce4574f8dea29bfcc76)), closes [#2](https://github.com/MustardSeedNetworks/stem/issues/2)
* **dataplane:** require full payload length in RFC2544/Y.1564 frame validators ([#410](https://github.com/MustardSeedNetworks/stem/issues/410)) ([1a2239c](https://github.com/MustardSeedNetworks/stem/commit/1a2239c7dded5978bcb449e0cfca12f76679487e))
* **dataplane:** return error on invalid OUI in UpdateConfig ([#11](https://github.com/MustardSeedNetworks/stem/issues/11)) ([499dcc3](https://github.com/MustardSeedNetworks/stem/commit/499dcc307d832a1d95dff7a8f5056a00e945d92b))
* **deps:** bump golang.org/x/net to v0.55.0 (GO-2026-5026) ([855f165](https://github.com/MustardSeedNetworks/stem/commit/855f1659df1b4ade02bde6b1678de9705070db32))
* **deps:** Bump golang.org/x/net to v0.55.0 (GO-2026-5026) ([4011ac4](https://github.com/MustardSeedNetworks/stem/commit/4011ac41a5598ce1268636d508ac224305c0e52d))
* **docs:** correct PR template 'cd web' -&gt; 'cd ui' ([#283](https://github.com/MustardSeedNetworks/stem/issues/283)) ([79c2782](https://github.com/MustardSeedNetworks/stem/commit/79c27821344623197fe24006c34b4736f0f05379))
* **docs:** correct stale v1.0.0 examples to 0.x ([#506](https://github.com/MustardSeedNetworks/stem/issues/506)) ([5a52387](https://github.com/MustardSeedNetworks/stem/commit/5a52387dd669949e3cbe0a350c7ccaf3dae2aacc))
* **e2e:** role-chip-test_master uses underscore not hyphen ([#388](https://github.com/MustardSeedNetworks/stem/issues/388)) ([8a3e683](https://github.com/MustardSeedNetworks/stem/commit/8a3e6833b0c56a7dbd67f841373c061d5a85c5e9))
* handle --help correctly in test command and smoke test runner ([6f7ad30](https://github.com/MustardSeedNetworks/stem/commit/6f7ad3007301bc4b14573b50fbf94adaa3af91e7))
* harden API security and resolve all open issues ([2e671ea](https://github.com/MustardSeedNetworks/stem/commit/2e671ea68f1a8ba3b9fcd1c201feac50262175d7))
* **i18n-es:** normalize accents and add missing diacritics (107 fixes) ([#321](https://github.com/MustardSeedNetworks/stem/issues/321)) ([c4e5870](https://github.com/MustardSeedNetworks/stem/commit/c4e58708a596b760447656261849a23e7b494abd))
* **i18n:** resolve 48 t() calls referencing missing EN locale keys ([#329](https://github.com/MustardSeedNetworks/stem/issues/329)) ([b0232aa](https://github.com/MustardSeedNetworks/stem/commit/b0232aaeee5362edd79c0dd3c42165a366b186bf))
* **i18n:** update document.lang on locale change for a11y ([#316](https://github.com/MustardSeedNetworks/stem/issues/316)) ([963bf12](https://github.com/MustardSeedNetworks/stem/commit/963bf128daa57e09a00d2da4414604922a5d5ce2))
* **license:** add RWMutex to Manager for safe concurrent access ([#312](https://github.com/MustardSeedNetworks/stem/issues/312)) ([cf8afe3](https://github.com/MustardSeedNetworks/stem/commit/cf8afe3c1559833a57bcba858431517b824e560a))
* **lint:** Clear gocognit, godoclint, nestif, tparallel ([#262](https://github.com/MustardSeedNetworks/stem/issues/262)) ([19a2234](https://github.com/MustardSeedNetworks/stem/commit/19a223489207abdcb3326a09190c9ef749301d7b))
* **lint:** Extract test-type + standard-name consts (partial goconst cleanup) ([#263](https://github.com/MustardSeedNetworks/stem/issues/263)) ([9bcb8aa](https://github.com/MustardSeedNetworks/stem/commit/9bcb8aac7feb4b53b19b1cabe673781db5b90698))
* **lint:** resolve all remaining lint issues ([fe4bac2](https://github.com/MustardSeedNetworks/stem/commit/fe4bac2f2b05785fcbbbc641e05513c93f3e89ba))
* **metrics:** serialize tests that share Prometheus counter labels ([3e413bc](https://github.com/MustardSeedNetworks/stem/commit/3e413bc196564221a31f5a4ced920cc446623e15))
* **modules:** resolve all golangci-lint warnings ([2fd1bad](https://github.com/MustardSeedNetworks/stem/commit/2fd1badd462b1ae5a997b925851e2a52c811ed18))
* prevent smoke test early exit on assertion failures ([7408218](https://github.com/MustardSeedNetworks/stem/commit/740821842f65a781c93667a5b92ca27ef09a14f1))
* **quality-gates:** honest exit codes, fmt-check, npm audit fix, CI/make parity ([#468](https://github.com/MustardSeedNetworks/stem/issues/468)) ([0993c8d](https://github.com/MustardSeedNetworks/stem/commit/0993c8d4246f07645e5e29de1e93da32154318b2))
* **reflector/web:** use writeJSON and secure CORS headers ([f121557](https://github.com/MustardSeedNetworks/stem/commit/f121557c5406fa4349bc9ef3fb5b9572e7fb977d))
* regenerate lockfiles to resolve esbuild vulnerability ([dbbcd7e](https://github.com/MustardSeedNetworks/stem/commit/dbbcd7e1d5cce153bf72c7a4a3e64cd0cfcc5e13))
* **release:** align stem release manifest with latest 0.x tag ([#500](https://github.com/MustardSeedNetworks/stem/issues/500)) ([7741954](https://github.com/MustardSeedNetworks/stem/commit/77419546ed29d6ca62e954676094ba8a74b3b46e))
* **release:** correct release-please config nesting (kill the 2.0.0) ([#512](https://github.com/MustardSeedNetworks/stem/issues/512)) ([0c315c5](https://github.com/MustardSeedNetworks/stem/commit/0c315c5f1a7e986b11ebc002df1fb657942c318a))
* **release:** force bash on container Syft step (pipefail) ([#507](https://github.com/MustardSeedNetworks/stem/issues/507)) ([e3dfd63](https://github.com/MustardSeedNetworks/stem/commit/e3dfd63f89e56843ccc69f898456d50a21323592))
* **release:** force next Stem release back to 0.x ([#504](https://github.com/MustardSeedNetworks/stem/issues/504)) ([365ab5b](https://github.com/MustardSeedNetworks/stem/commit/365ab5b7c542adc16821f98487744ed1ee275895))
* **release:** Replace broken SLSA generator with attest-build-provenance ([#208](https://github.com/MustardSeedNetworks/stem/issues/208)) ([4af33d0](https://github.com/MustardSeedNetworks/stem/commit/4af33d0d4b56bcb02da8cdcd9babce8b09550088))
* **release:** revert invalid 1.0.0 changelog ([#498](https://github.com/MustardSeedNetworks/stem/issues/498)) ([bc2d53b](https://github.com/MustardSeedNetworks/stem/commit/bc2d53b356cc74d27297cd85037be1b60049bbbf))
* **release:** use root release-please manifest ([#502](https://github.com/MustardSeedNetworks/stem/issues/502)) ([1f5ff94](https://github.com/MustardSeedNetworks/stem/commit/1f5ff941cb297ad495eced773590b66285853854))
* resolve 15 frontend-backend integration issues ([1560a2f](https://github.com/MustardSeedNetworks/stem/commit/1560a2f54369b65b7bb063151b3341c856896295))
* resolve all lint warnings and errors ([134b8ab](https://github.com/MustardSeedNetworks/stem/commit/134b8abffbe04324bf02779ee18304dd4de16a54))
* resolve concurrent request hang in smoke test ([22b9083](https://github.com/MustardSeedNetworks/stem/commit/22b9083c44ea27a95c49751f5edb46e9ea8f5851))
* resolve errcheck and gocritic lint warnings ([7eefef9](https://github.com/MustardSeedNetworks/stem/commit/7eefef9c11b899147d427dda2d49771f9df89b86))
* resolve golangci-lint warnings and wire remaining module executors ([a997f25](https://github.com/MustardSeedNetworks/stem/commit/a997f2507d7d3ef56013c9d9e813ac5d0f7a2bd5))
* **rpm:** add user/group Provides for Fedora compatibility ([a539c93](https://github.com/MustardSeedNetworks/stem/commit/a539c93f32b401441c7fb7cb723bcb726a187a76))
* **rpm:** auto-enable and start stem service on install ([a662684](https://github.com/MustardSeedNetworks/stem/commit/a662684d2f3e03d7cf77018e690baa3402f51f87))
* **scripts:** clean up all shellcheck warnings + pin severity=warning ([#307](https://github.com/MustardSeedNetworks/stem/issues/307)) ([43c2d62](https://github.com/MustardSeedNetworks/stem/commit/43c2d62f64ffaad5636343adfa51568f53105a8b))
* **scripts:** deploy-validate default scheme=https + port=8444 ([#292](https://github.com/MustardSeedNetworks/stem/issues/292)) ([acdf2a6](https://github.com/MustardSeedNetworks/stem/commit/acdf2a684758a25810a972e11582a55f388fd797))
* **security:** add TLS, httpOnly cookies, and security headers ([04082fb](https://github.com/MustardSeedNetworks/stem/commit/04082fbd8743ad4872e141250a84e5949896d090))
* **security:** auth-gate /mode /settings /interfaces /stats + first-run hardening ([#340](https://github.com/MustardSeedNetworks/stem/issues/340), [#356](https://github.com/MustardSeedNetworks/stem/issues/356)) ([#357](https://github.com/MustardSeedNetworks/stem/issues/357)) ([5cd6489](https://github.com/MustardSeedNetworks/stem/commit/5cd64895992b02166f7566e44047bc6020a90cfa))
* **security:** bump Go 1.26.5 and gate Trivy SARIF ([#496](https://github.com/MustardSeedNetworks/stem/issues/496)) ([a7aa351](https://github.com/MustardSeedNetworks/stem/commit/a7aa351157e59a1dec259cdb00ee4a4bc0de06d6))
* **security:** complete Phase 1 critical security fixes ([9f42f6c](https://github.com/MustardSeedNetworks/stem/commit/9f42f6cd2dbf86466c205ec96f097cb5d3ce0e06))
* **security:** Hardcode HTTPS-only auth, cipher overflow safety, fixture renames ([#1070](https://github.com/MustardSeedNetworks/stem/issues/1070)) ([#260](https://github.com/MustardSeedNetworks/stem/issues/260)) ([de2d166](https://github.com/MustardSeedNetworks/stem/commit/de2d16677f25ac2a5fc1f9200a7f00703fcbec13))
* **security:** prevent rate limiter memory exhaustion DoS ([#112](https://github.com/MustardSeedNetworks/stem/issues/112)) ([d32c8be](https://github.com/MustardSeedNetworks/stem/commit/d32c8be217001a25af347d4d43c9c25bc49d1bd0))
* **security:** resolve gosec issues and improve auth test coverage ([2b342d3](https://github.com/MustardSeedNetworks/stem/commit/2b342d3f5ebd1117493fac14f38500ceb43e17d9))
* **security:** scope generated TLS certificate writes ([83f6cef](https://github.com/MustardSeedNetworks/stem/commit/83f6cef51e216a8c2a9b7c6e713fc064541de697))
* **server:** clean lint issues ([652af1c](https://github.com/MustardSeedNetworks/stem/commit/652af1c8df5c86e1dcd0b1d7320cb453a8e73e2e))
* set vite outDir to internal/api/dist for Go embed ([500f676](https://github.com/MustardSeedNetworks/stem/commit/500f6765ecd8001738b917234e173a0fc40fb389))
* smoke test handles missing C dataplane gracefully ([6f34d6f](https://github.com/MustardSeedNetworks/stem/commit/6f34d6f261839b56f2cb8ec65af46b7e9a8220e5))
* **smoke:** annotate STEM_AUTH_PASSWORD assignment as gitleaks:allow ([#389](https://github.com/MustardSeedNetworks/stem/issues/389)) ([579774e](https://github.com/MustardSeedNetworks/stem/commit/579774ebc81bb196f1da381f9ba7904831d7ccb8))
* **systemd:** remove invalid --config flag from service file ([5e0f2c0](https://github.com/MustardSeedNetworks/stem/commit/5e0f2c04404101188f104a376d6eea4372b778f2))
* **tests:** add captureStdout helper for error-checked output capture ([d139a30](https://github.com/MustardSeedNetworks/stem/commit/d139a308d930ee118c4bf9be9f02e40ed08b2497))
* **tests:** fix errcheck warnings in test files ([#7](https://github.com/MustardSeedNetworks/stem/issues/7)) ([3161abd](https://github.com/MustardSeedNetworks/stem/commit/3161abd9d2d99f3f9875ba7ffb531aebc2d7b639))
* **tests:** gate remaining measure tests under -short ([#201](https://github.com/MustardSeedNetworks/stem/issues/201)) ([b0fc1be](https://github.com/MustardSeedNetworks/stem/commit/b0fc1be9382e540c9ae252445de392db22e7a696))
* **tests:** improve test coverage and fix all lint issues ([29652b9](https://github.com/MustardSeedNetworks/stem/commit/29652b9148526d2736e67f3fa0082e961234c473))
* **tests:** make race detector pass on Linux + CGO ([#200](https://github.com/MustardSeedNetworks/stem/issues/200)) ([23cb945](https://github.com/MustardSeedNetworks/stem/commit/23cb9458dd5328361591743b2ccb1de468308597))
* **tests:** resolve all exhaustruct lint issues in test files ([c6a30c8](https://github.com/MustardSeedNetworks/stem/commit/c6a30c8c881538f9525669e58c39c050bb976182))
* **tests:** resolve goroutine leaks and auth test failures ([c7c56e5](https://github.com/MustardSeedNetworks/stem/commit/c7c56e5fdd0c069ce483bbbd2a9b055e682d27a7))
* **tests:** use SetOutput for proper stdout capture in help tests ([53cd204](https://github.com/MustardSeedNetworks/stem/commit/53cd20465f3085363c5fb249e5593cd3e2b00765))
* **ui,api:** replace hardcoded "0.1.0" with /__version + add the endpoint ([#212](https://github.com/MustardSeedNetworks/stem/issues/212)) ([69fe359](https://github.com/MustardSeedNetworks/stem/commit/69fe359dbaffcaf7f8a5fd73bd62a175ed9c0948))
* **ui:** add explicit type annotations in HelpDrawer ([c263cff](https://github.com/MustardSeedNetworks/stem/commit/c263cff2dd4f58f39d72d7dd3bf5a175c373b06a))
* **ui:** add logging for silently ignored errors ([#113](https://github.com/MustardSeedNetworks/stem/issues/113)) ([0b8b110](https://github.com/MustardSeedNetworks/stem/commit/0b8b1109903db62b0cddf9ad6837434a8d5d2f19))
* **ui:** add role=alert to stem login error display ([#385](https://github.com/MustardSeedNetworks/stem/issues/385)) ([d4a76a7](https://github.com/MustardSeedNetworks/stem/commit/d4a76a7b8124ebc0cc2fe3ef68a2c4acc3a483cb))
* **ui:** close token-gate escapes in themeComponents + narrow the gate (S5) ([#425](https://github.com/MustardSeedNetworks/stem/issues/425)) ([483b7b6](https://github.com/MustardSeedNetworks/stem/commit/483b7b6f72e535a04e33cea8e01faa4468b896e0))
* **ui:** complete httpOnly cookie auth migration ([1c987f0](https://github.com/MustardSeedNetworks/stem/commit/1c987f0b8cbe46546e27915a8ee4b79b41d8ad82))
* **ui:** correct import casing and add explicit type annotations ([4e59556](https://github.com/MustardSeedNetworks/stem/commit/4e595568261d9a0453311b272d0cff17bafa4650))
* **ui:** correct import path casing for RFC/TSN components ([96d056c](https://github.com/MustardSeedNetworks/stem/commit/96d056c78030f84dcb35d8fcfbd8c2c68002cc82))
* **ui:** drop sidebar-*-button testids on the mobile aside copy ([#381](https://github.com/MustardSeedNetworks/stem/issues/381)) ([b91ce7e](https://github.com/MustardSeedNetworks/stem/commit/b91ce7e9d425ab964bfcb57083c6c3ee88e69d9b))
* **ui:** enable erasableSyntaxOnly + refactor ApiError TS-only syntax ([#290](https://github.com/MustardSeedNetworks/stem/issues/290)) ([1cc7d6a](https://github.com/MustardSeedNetworks/stem/commit/1cc7d6a5f3b19437659ee3d7c7aa2bbdcf1842e9)), closes [#285](https://github.com/MustardSeedNetworks/stem/issues/285)
* **ui:** give module-certify a distinct violet hue (S7) ([#430](https://github.com/MustardSeedNetworks/stem/issues/430)) ([5ab0891](https://github.com/MustardSeedNetworks/stem/commit/5ab089133cd7aa6e110f1b47d0cc50f156e3173a))
* **ui:** i18n the Account nav group label (S3) ([#419](https://github.com/MustardSeedNetworks/stem/issues/419)) ([4922212](https://github.com/MustardSeedNetworks/stem/commit/49222125166f66f6404a81e8a47e31c137211429))
* **ui:** render sidebar product name from t('app.title'), not hardcoded ([#350](https://github.com/MustardSeedNetworks/stem/issues/350)) ([446b639](https://github.com/MustardSeedNetworks/stem/commit/446b6390f4353378d0b8b55c2d6721a39d1807b2))
* **ui:** repair token-discipline guard and close white/black color leaks ([#361](https://github.com/MustardSeedNetworks/stem/issues/361)) ([e33fd7f](https://github.com/MustardSeedNetworks/stem/commit/e33fd7fe0df7067a0f35a0349a76c49ec870c884))
* **ui:** replace undefined status-danger token with status-error ([#366](https://github.com/MustardSeedNetworks/stem/issues/366)) ([69e1e30](https://github.com/MustardSeedNetworks/stem/commit/69e1e30b78244226307d42d2ee46870190de9b18))
* **ui:** stop emitted vite.config.js shadowing vite.config.ts ([#416](https://github.com/MustardSeedNetworks/stem/issues/416)) ([65421cd](https://github.com/MustardSeedNetworks/stem/commit/65421cd7697de8ebfd4a1eb7f8317e0aae6e30a2))
* **ui:** suppress node dep0205 build warning ([2ffcaf8](https://github.com/MustardSeedNetworks/stem/commit/2ffcaf88819ec55016133e03e76255d9aff74484))
* update Logf function callers in main.go ([1fc6c9a](https://github.com/MustardSeedNetworks/stem/commit/1fc6c9a002e333ee8387174977a8a30108324a1e))
* update test types to use module-prefixed names ([3b6d7a7](https://github.com/MustardSeedNetworks/stem/commit/3b6d7a7eca89d6f00cc1de491b15e411c50f7c0f))
* **vite:** stop inlining font assets as data: URLs (CSP fix) ([2f3099f](https://github.com/MustardSeedNetworks/stem/commit/2f3099fef8ed508bfc1fe1651a31aafa639d90c4))
* **vite:** Stop inlining font assets as data: URLs (CSP fix) ([96b4b8a](https://github.com/MustardSeedNetworks/stem/commit/96b4b8a812dcaacb79907df73cc017755949e0c2))
* **web:** add interface validation to handleSettings ([#4](https://github.com/MustardSeedNetworks/stem/issues/4)) ([71578cc](https://github.com/MustardSeedNetworks/stem/commit/71578ccf927acb7958745900e6eb8729f508c1a9))
* **web:** add observability for config update operations ([#5](https://github.com/MustardSeedNetworks/stem/issues/5)) ([a9eea18](https://github.com/MustardSeedNetworks/stem/commit/a9eea186447f2acef2f585d428790a018f25cab9))
* **web:** add writeJSON error handling and HTTP server timeouts ([c6a65e5](https://github.com/MustardSeedNetworks/stem/commit/c6a65e5e70a55ca7ff9cb64e6907bd4f0fcf82a9))
* **web:** implement actual test execution via module executors ([#9](https://github.com/MustardSeedNetworks/stem/issues/9)) ([b23eb48](https://github.com/MustardSeedNetworks/stem/commit/b23eb48b877b6b8975b12e7391ed2e65b9a3eecf))
* wire reflector API config/stats to dataplane and add stop support ([fc95ea0](https://github.com/MustardSeedNetworks/stem/commit/fc95ea09cc7af43a3f62f3024fe2c57bbbbe1ca3))


### Performance Improvements

* **e2e:** bump CI workers 1-&gt;2 and retries 2-&gt;1 ([#255](https://github.com/MustardSeedNetworks/stem/issues/255)) ([6b8c658](https://github.com/MustardSeedNetworks/stem/commit/6b8c65891f95b62c0a6b9200b22c3dc61739d5ef))
* **tests:** optimize test performance with caching and fast bcrypt ([e4364e7](https://github.com/MustardSeedNetworks/stem/commit/e4364e71ab0d8cf43042680516903ec0fb7e3582))
* **ui:** split vendor chunks, add bundle analyzer ([#417](https://github.com/MustardSeedNetworks/stem/issues/417)) ([cd30725](https://github.com/MustardSeedNetworks/stem/commit/cd3072579de14cfbf5a35fbc2076ad8ddcb2e82b))

## [0.23.1](https://github.com/krisarmstrong/stem/compare/v0.23.0...v0.23.1) (2026-05-30)


### Bug Fixes

* **e2e:** role-chip-test_master uses underscore not hyphen ([#388](https://github.com/krisarmstrong/stem/issues/388)) ([8a3e683](https://github.com/krisarmstrong/stem/commit/8a3e6833b0c56a7dbd67f841373c061d5a85c5e9))
* **smoke:** annotate STEM_AUTH_PASSWORD assignment as gitleaks:allow ([#389](https://github.com/krisarmstrong/stem/issues/389)) ([579774e](https://github.com/krisarmstrong/stem/commit/579774ebc81bb196f1da381f9ba7904831d7ccb8))
* **ui:** add role=alert to stem login error display ([#385](https://github.com/krisarmstrong/stem/issues/385)) ([d4a76a7](https://github.com/krisarmstrong/stem/commit/d4a76a7b8124ebc0cc2fe3ef68a2c4acc3a483cb))
* **ui:** drop sidebar-*-button testids on the mobile aside copy ([#381](https://github.com/krisarmstrong/stem/issues/381)) ([b91ce7e](https://github.com/krisarmstrong/stem/commit/b91ce7e9d425ab964bfcb57083c6c3ee88e69d9b))

## [0.23.0](https://github.com/krisarmstrong/stem/compare/v0.22.0...v0.23.0) (2026-05-29)


### Features

* **a11y:** axe-core test harness for the Button primitives ([#370](https://github.com/krisarmstrong/stem/issues/370)) ([991c92f](https://github.com/krisarmstrong/stem/commit/991c92f9fbf572a6d2278e1315a3995f0a1cb29b))
* **cli:** help entries for tui/list-tests/install-ca + completeness test ([#371](https://github.com/krisarmstrong/stem/issues/371)) ([85d56a1](https://github.com/krisarmstrong/stem/commit/85d56a1b00ff71e5693906eecca4bfb866414b52))
* **help:** surface version in HelpDrawer header (in-app About) ([#372](https://github.com/krisarmstrong/stem/issues/372)) ([86b76b5](https://github.com/krisarmstrong/stem/commit/86b76b5669d022b8dfe95a087d19421f727312f5))

## [0.22.0](https://github.com/krisarmstrong/stem/compare/v0.21.4...v0.22.0) (2026-05-29)


### Features

* **i18n:** en/es key parity + DNT compliance test (stem) ([#373](https://github.com/krisarmstrong/stem/issues/373)) ([f36d954](https://github.com/krisarmstrong/stem/commit/f36d95410515398467e17f9d72c23bb5b2bde15b))

## [0.21.4](https://github.com/krisarmstrong/stem/compare/v0.21.3...v0.21.4) (2026-05-29)


### Bug Fixes

* **ui:** replace undefined status-danger token with status-error ([#366](https://github.com/krisarmstrong/stem/issues/366)) ([69e1e30](https://github.com/krisarmstrong/stem/commit/69e1e30b78244226307d42d2ee46870190de9b18))

## [0.21.3](https://github.com/krisarmstrong/stem/compare/v0.21.2...v0.21.3) (2026-05-29)


### Bug Fixes

* **ui:** repair token-discipline guard and close white/black color leaks ([#361](https://github.com/krisarmstrong/stem/issues/361)) ([e33fd7f](https://github.com/krisarmstrong/stem/commit/e33fd7fe0df7067a0f35a0349a76c49ec870c884))

## [0.21.2](https://github.com/krisarmstrong/stem/compare/v0.21.1...v0.21.2) (2026-05-29)


### Bug Fixes

* **security:** auth-gate /mode /settings /interfaces /stats + first-run hardening ([#340](https://github.com/krisarmstrong/stem/issues/340), [#356](https://github.com/krisarmstrong/stem/issues/356)) ([#357](https://github.com/krisarmstrong/stem/issues/357)) ([5cd6489](https://github.com/krisarmstrong/stem/commit/5cd64895992b02166f7566e44047bc6020a90cfa))

## [0.21.1](https://github.com/krisarmstrong/stem/compare/v0.21.0...v0.21.1) (2026-05-28)


### Bug Fixes

* **ui:** render sidebar product name from t('app.title'), not hardcoded ([#350](https://github.com/krisarmstrong/stem/issues/350)) ([446b639](https://github.com/krisarmstrong/stem/commit/446b6390f4353378d0b8b55c2d6721a39d1807b2))

## [0.21.0](https://github.com/krisarmstrong/stem/compare/v0.20.0...v0.21.0) (2026-05-28)


### Features

* **ui:** canonical shell — modernize Sidebar + PageHeader (Phase 1) ([#339](https://github.com/krisarmstrong/stem/issues/339)) ([3983689](https://github.com/krisarmstrong/stem/commit/39836892a591fd847c615df8616a181fb22ddd6c))


### Bug Fixes

* **ci:** unblock main — race in sse, lighthouse cert, e2e selectors ([#345](https://github.com/krisarmstrong/stem/issues/345)) ([533f7f8](https://github.com/krisarmstrong/stem/commit/533f7f8de044cbf88222ea006ee47057d664d092))
* **ci:** unblock stem main — PageHeader testid, E2E selector, robots.txt ([#347](https://github.com/krisarmstrong/stem/issues/347)) ([6a5de95](https://github.com/krisarmstrong/stem/commit/6a5de95ca0a18b1ea93be20e07cc09553b6b758f))

## [0.20.0](https://github.com/krisarmstrong/stem/compare/v0.19.0...v0.20.0) (2026-05-27)


### Features

* **api:** port seed's strict JSON decode helpers ([#320](https://github.com/krisarmstrong/stem/issues/320)) ([#322](https://github.com/krisarmstrong/stem/issues/322)) ([9499f86](https://github.com/krisarmstrong/stem/commit/9499f86612c168fad10c4110c581f4bd28415abf))
* **forms:** adopt react-hook-form + valibot resolver, Y.1564 pilot ([#325](https://github.com/krisarmstrong/stem/issues/325)) ([#328](https://github.com/krisarmstrong/stem/issues/328)) ([bf7937a](https://github.com/krisarmstrong/stem/commit/bf7937aa0dfa062469e7ace706c3dbc2254c944c))
* **forms:** adopt react-hook-form for MFA setup + disable ([#325](https://github.com/krisarmstrong/stem/issues/325)) ([#331](https://github.com/krisarmstrong/stem/issues/331)) ([92cffef](https://github.com/krisarmstrong/stem/commit/92cffef7240aad661ece2130fe8006f9670cab40))
* **forms:** finish react-hook-form rollout — App.tsx auth + Recovery + Setup ([#332](https://github.com/krisarmstrong/stem/issues/332)) ([#333](https://github.com/krisarmstrong/stem/issues/333)) ([2afb218](https://github.com/krisarmstrong/stem/commit/2afb218a9a40e030cf89dd3c3b2b8f40d84ff1f0))
* **forms:** sweep 6 remaining ConfigForms onto react-hook-form ([#325](https://github.com/krisarmstrong/stem/issues/325)) ([#330](https://github.com/krisarmstrong/stem/issues/330)) ([224b39d](https://github.com/krisarmstrong/stem/commit/224b39d5d5e4d7f873bdce2162db0502ee16e2e7))
* **i18n:** add per-repo dynamic-prefixes allowlist for check-keys.py ([#335](https://github.com/krisarmstrong/stem/issues/335)) ([cd6a793](https://github.com/krisarmstrong/stem/commit/cd6a793e5faf13b5d4efc93d8c2b94de8564c9f5))
* **i18n:** add useLocale hook + migrate HelpDrawer plurals ([#324](https://github.com/krisarmstrong/stem/issues/324)) ([771a07c](https://github.com/krisarmstrong/stem/commit/771a07c091b79223bef45d00b0987ec4ff8c394b))
* **i18n:** extract ModuleCard a11y strings to locale keys ([#319](https://github.com/krisarmstrong/stem/issues/319)) ([56eacd5](https://github.com/krisarmstrong/stem/commit/56eacd59917218651c9d179067a7b2709ea2d3ee))
* **i18n:** port check-keys.py + add phase 6 unit tests ([#327](https://github.com/krisarmstrong/stem/issues/327)) ([85a3382](https://github.com/krisarmstrong/stem/commit/85a3382a3597b893223fe9e0461a740919046fe8))


### Bug Fixes

* **auth:** remove t.Parallel from HIBP tests that mutate shared endpoint ([#315](https://github.com/krisarmstrong/stem/issues/315)) ([08ef121](https://github.com/krisarmstrong/stem/commit/08ef121f47546d52e846afb741e51f58ab32dee9))
* **i18n-es:** normalize accents and add missing diacritics (107 fixes) ([#321](https://github.com/krisarmstrong/stem/issues/321)) ([c4e5870](https://github.com/krisarmstrong/stem/commit/c4e58708a596b760447656261849a23e7b494abd))
* **i18n:** resolve 48 t() calls referencing missing EN locale keys ([#329](https://github.com/krisarmstrong/stem/issues/329)) ([b0232aa](https://github.com/krisarmstrong/stem/commit/b0232aaeee5362edd79c0dd3c42165a366b186bf))
* **i18n:** update document.lang on locale change for a11y ([#316](https://github.com/krisarmstrong/stem/issues/316)) ([963bf12](https://github.com/krisarmstrong/stem/commit/963bf128daa57e09a00d2da4414604922a5d5ce2))

## [0.19.0](https://github.com/krisarmstrong/stem/compare/v0.18.1...v0.19.0) (2026-05-26)


### Features

* **i18n:** add errors.license.* keys for tier-gating UI ([#313](https://github.com/krisarmstrong/stem/issues/313)) ([0e406de](https://github.com/krisarmstrong/stem/commit/0e406de96680b32f3dcdf54a794d9331ec8b47cd))

## [0.18.1](https://github.com/krisarmstrong/stem/compare/v0.18.0...v0.18.1) (2026-05-26)


### Bug Fixes

* **license:** add RWMutex to Manager for safe concurrent access ([#312](https://github.com/krisarmstrong/stem/issues/312)) ([cf8afe3](https://github.com/krisarmstrong/stem/commit/cf8afe3c1559833a57bcba858431517b824e560a))
* **scripts:** clean up all shellcheck warnings + pin severity=warning ([#307](https://github.com/krisarmstrong/stem/issues/307)) ([43c2d62](https://github.com/krisarmstrong/stem/commit/43c2d62f64ffaad5636343adfa51568f53105a8b))

## [0.18.0](https://github.com/krisarmstrong/stem/compare/v0.17.2...v0.18.0) (2026-05-25)


### Features

* **api:** add go-playground/validator + tags on hot DTOs ([#294](https://github.com/krisarmstrong/stem/issues/294)) ([95236b5](https://github.com/krisarmstrong/stem/commit/95236b564fb25312a433fef35b3f6a453d469e33))
* **api:** port invopop/jsonschema generator from NIAC ([#297](https://github.com/krisarmstrong/stem/issues/297)) ([d489eef](https://github.com/krisarmstrong/stem/commit/d489eef332981b2b18ecdf2b30afd50385ebb4d4)), closes [#269](https://github.com/krisarmstrong/stem/issues/269)
* **ui:** harden RoleContext with valibot schemas ([#295](https://github.com/krisarmstrong/stem/issues/295)) ([ef93f25](https://github.com/krisarmstrong/stem/commit/ef93f251f5a0dbd3dc0028f372b33412f5ef956a)), closes [#272](https://github.com/krisarmstrong/stem/issues/272)


### Bug Fixes

* **ci:** inject UIBuildHash ldflag (Universal Build Contract) ([#282](https://github.com/krisarmstrong/stem/issues/282)) ([ca443be](https://github.com/krisarmstrong/stem/commit/ca443be20f491f7dcb36785e4eb485248006c2f6))
* **ci:** trigger CodeQL on PR + push + weekly schedule ([#293](https://github.com/krisarmstrong/stem/issues/293)) ([736fed4](https://github.com/krisarmstrong/stem/commit/736fed43badd1852109845ee1011f4b452f8f539))
* **ci:** verify UIBuildHash embedded in built binary ([#286](https://github.com/krisarmstrong/stem/issues/286)) ([b35a6f4](https://github.com/krisarmstrong/stem/commit/b35a6f4d1383f31a41fe8510a8e64396a9cf310a))
* **docs:** correct PR template 'cd web' -&gt; 'cd ui' ([#283](https://github.com/krisarmstrong/stem/issues/283)) ([79c2782](https://github.com/krisarmstrong/stem/commit/79c27821344623197fe24006c34b4736f0f05379))
* **scripts:** deploy-validate default scheme=https + port=8444 ([#292](https://github.com/krisarmstrong/stem/issues/292)) ([acdf2a6](https://github.com/krisarmstrong/stem/commit/acdf2a684758a25810a972e11582a55f388fd797))
* **ui:** enable erasableSyntaxOnly + refactor ApiError TS-only syntax ([#290](https://github.com/krisarmstrong/stem/issues/290)) ([1cc7d6a](https://github.com/krisarmstrong/stem/commit/1cc7d6a5f3b19437659ee3d7c7aa2bbdcf1842e9)), closes [#285](https://github.com/krisarmstrong/stem/issues/285)

## [0.17.2](https://github.com/krisarmstrong/stem/compare/v0.17.1...v0.17.2) (2026-05-25)


### Bug Fixes

* **lint:** Clear gocognit, godoclint, nestif, tparallel ([#262](https://github.com/krisarmstrong/stem/issues/262)) ([19a2234](https://github.com/krisarmstrong/stem/commit/19a223489207abdcb3326a09190c9ef749301d7b))
* **lint:** Extract test-type + standard-name consts (partial goconst cleanup) ([#263](https://github.com/krisarmstrong/stem/issues/263)) ([9bcb8aa](https://github.com/krisarmstrong/stem/commit/9bcb8aac7feb4b53b19b1cabe673781db5b90698))
* **security:** Hardcode HTTPS-only auth, cipher overflow safety, fixture renames ([#1070](https://github.com/krisarmstrong/stem/issues/1070)) ([#260](https://github.com/krisarmstrong/stem/issues/260)) ([de2d166](https://github.com/krisarmstrong/stem/commit/de2d16677f25ac2a5fc1f9200a7f00703fcbec13))

## [0.17.1](https://github.com/krisarmstrong/stem/compare/v0.17.0...v0.17.1) (2026-05-22)


### Performance Improvements

* **e2e:** bump CI workers 1-&gt;2 and retries 2-&gt;1 ([#255](https://github.com/krisarmstrong/stem/issues/255)) ([6b8c658](https://github.com/krisarmstrong/stem/commit/6b8c65891f95b62c0a6b9200b22c3dc61739d5ef))

## [0.17.0](https://github.com/krisarmstrong/stem/compare/v0.16.0...v0.17.0) (2026-05-22)


### Features

* **theme:** add themeTypography barrel module (Phase 3) ([0f69005](https://github.com/krisarmstrong/stem/commit/0f690053c698696fe7bfc860b4b7690c4fcf5c1f))
* **theme:** adopt botanical-earth surface palette (Phase 4) ([d82ae9d](https://github.com/krisarmstrong/stem/commit/d82ae9d29a1f28b8d56dac4fc38746f9fae43549))
* **theme:** Apply 2026-05-22 brand audit — Stem becomes blue ([24576de](https://github.com/krisarmstrong/stem/commit/24576de60478f062cd23430bfe21c18848d3ec91))
* **theme:** fix button contrast against constant brand anchor (Phase 7) ([901eb9b](https://github.com/krisarmstrong/stem/commit/901eb9b04bb4797ddf9c96771102ace018b0505b))
* **theme:** identity shift — Stem becomes blue (Phase 5) ([0475681](https://github.com/krisarmstrong/stem/commit/04756815530f0854c8a580003ce06c7ab33ac28a))
* **theme:** self-host Inter + JetBrains Mono via [@fontsource-variable](https://github.com/fontsource-variable) (Phase 2) ([78459f0](https://github.com/krisarmstrong/stem/commit/78459f0e1eb58b146c4fb284dc66f23e246eb562))
* **theme:** swap status palette to canonical brand-tied anchors (Phase 1) ([40e298c](https://github.com/krisarmstrong/stem/commit/40e298c63daa676d2c3d8b66b070d6e0dd8c9d48))


### Bug Fixes

* **deps:** bump golang.org/x/net to v0.55.0 (GO-2026-5026) ([855f165](https://github.com/krisarmstrong/stem/commit/855f1659df1b4ade02bde6b1678de9705070db32))
* **deps:** Bump golang.org/x/net to v0.55.0 (GO-2026-5026) ([4011ac4](https://github.com/krisarmstrong/stem/commit/4011ac41a5598ce1268636d508ac224305c0e52d))
* **vite:** stop inlining font assets as data: URLs (CSP fix) ([2f3099f](https://github.com/krisarmstrong/stem/commit/2f3099fef8ed508bfc1fe1651a31aafa639d90c4))
* **vite:** Stop inlining font assets as data: URLs (CSP fix) ([96b4b8a](https://github.com/krisarmstrong/stem/commit/96b4b8a812dcaacb79907df73cc017755949e0c2))

## [0.16.0](https://github.com/krisarmstrong/stem/compare/v0.15.0...v0.16.0) (2026-05-22)


### Features

* **stories:** Primitive Storybook coverage + biome pin (Wave 5 / [#236](https://github.com/krisarmstrong/stem/issues/236)) ([#241](https://github.com/krisarmstrong/stem/issues/241)) ([b26dc80](https://github.com/krisarmstrong/stem/commit/b26dc804f04768ca20d85a5515d5f79d971fd308))
* **ui:** expand UI primitive barrel exports (Wave 5 / [#236](https://github.com/krisarmstrong/stem/issues/236)) ([#240](https://github.com/krisarmstrong/stem/issues/240)) ([798772b](https://github.com/krisarmstrong/stem/commit/798772b96fa9c2d954d1eac2982070d2f4123df1))

## [0.15.0](https://github.com/krisarmstrong/stem/compare/v0.14.0...v0.15.0) (2026-05-20)


### Features

* **auth:** argon2id password hashing + zxcvbn strength + hibp breach check ([#233](https://github.com/krisarmstrong/stem/issues/233)) ([4d85f83](https://github.com/krisarmstrong/stem/commit/4d85f83a626c25b07ae683365f98a0672c8957f8))
* **auth:** TOTP MFA + WebAuthn passkeys (Wave 3) ([#234](https://github.com/krisarmstrong/stem/issues/234)) ([91fcfac](https://github.com/krisarmstrong/stem/commit/91fcfacfdeebe2eadc81579cc0cf8ce7980991e9))
* **ci:** Add provenance_only mode for SLSA backfill ([#75](https://github.com/krisarmstrong/stem/issues/75)) ([#226](https://github.com/krisarmstrong/stem/issues/226)) ([04af510](https://github.com/krisarmstrong/stem/commit/04af510af5e4cd95b610e17c3179769fdaa18a53))
* tls by default + canonical port 8444 + http redirector + csrf fail-closed ([#232](https://github.com/krisarmstrong/stem/issues/232)) ([406bc43](https://github.com/krisarmstrong/stem/commit/406bc43d68675aa71b0828ec029523c385abe19e))
* **ui,api:** Reflector platform-guard + E2E cleanup of imaginary-UI specs ([#70](https://github.com/krisarmstrong/stem/issues/70) / [#64](https://github.com/krisarmstrong/stem/issues/64)) ([#224](https://github.com/krisarmstrong/stem/issues/224)) ([d765f62](https://github.com/krisarmstrong/stem/commit/d765f6224a2e0e302b579a71b19b94a70621c6e3))
* **ui,api:** Wire RoleChip to backend mode-switch endpoint ([#74](https://github.com/krisarmstrong/stem/issues/74)) ([#225](https://github.com/krisarmstrong/stem/issues/225)) ([cf69a9d](https://github.com/krisarmstrong/stem/commit/cf69a9d38feba0b8add742e8a808885dfa41f5e0))


### Bug Fixes

* **auth:** Serialise HIBP test seams behind a sync.RWMutex ([#235](https://github.com/krisarmstrong/stem/issues/235)) ([5f87f35](https://github.com/krisarmstrong/stem/commit/5f87f35a7f7e5358056e0adc9d7c54470df49cc1))
* **ci:** add target_tag input to SLSA backfill ([#75](https://github.com/krisarmstrong/stem/issues/75) follow-up) ([#228](https://github.com/krisarmstrong/stem/issues/228)) ([6e00400](https://github.com/krisarmstrong/stem/commit/6e0040087d2fdf81baddff14d5f544e2158ffa52))
* **ci:** unescape apostrophe in target_tag description ([#229](https://github.com/krisarmstrong/stem/issues/229)) ([e0c3d16](https://github.com/krisarmstrong/stem/commit/e0c3d16120d2265e050a1e5c5c7cbc31be5bc5c0))

## [0.14.0](https://github.com/krisarmstrong/stem/compare/v0.13.3...v0.14.0) (2026-05-19)


### Features

* Graceful port fallback when canonical port is in use ([#69](https://github.com/krisarmstrong/stem/issues/69)) ([#222](https://github.com/krisarmstrong/stem/issues/222)) ([750704b](https://github.com/krisarmstrong/stem/commit/750704b766b6e3d46be02de5628593196c0dacec))

## [0.13.3](https://github.com/krisarmstrong/stem/compare/v0.13.2...v0.13.3) (2026-05-19)


### Bug Fixes

* **ci:** point Lighthouse at the real served URLs ([#65](https://github.com/krisarmstrong/stem/issues/65)) ([#220](https://github.com/krisarmstrong/stem/issues/220)) ([cde7653](https://github.com/krisarmstrong/stem/commit/cde7653e76c771bcc8f497c0cba8cdd419f974ed))

## [0.13.2](https://github.com/krisarmstrong/stem/compare/v0.13.1...v0.13.2) (2026-05-18)


### Bug Fixes

* **api:** add SPA fallback for client-side routes ([#214](https://github.com/krisarmstrong/stem/issues/214)) ([ae5a51a](https://github.com/krisarmstrong/stem/commit/ae5a51aae68002b0b83f7f7624a2e423d765bef0))

## [0.13.1](https://github.com/krisarmstrong/stem/compare/v0.13.0...v0.13.1) (2026-05-18)


### Bug Fixes

* **ui,api:** replace hardcoded "0.1.0" with /__version + add the endpoint ([#212](https://github.com/krisarmstrong/stem/issues/212)) ([69fe359](https://github.com/krisarmstrong/stem/commit/69fe359dbaffcaf7f8a5fd73bd62a175ed9c0948))

## [0.13.0](https://github.com/krisarmstrong/stem/compare/v0.12.1...v0.13.0) (2026-05-18)


### Features

* **ui:** Flat sidebar + header role-chip + slimmed Settings + valid-interface filter ([#210](https://github.com/krisarmstrong/stem/issues/210)) ([1cb58bd](https://github.com/krisarmstrong/stem/commit/1cb58bd04693f1cd72597a3a1a868ecd504c8e19))

## [0.12.1](https://github.com/krisarmstrong/stem/compare/v0.12.0...v0.12.1) (2026-05-18)


### Bug Fixes

* **release:** Replace broken SLSA generator with attest-build-provenance ([#208](https://github.com/krisarmstrong/stem/issues/208)) ([4af33d0](https://github.com/krisarmstrong/stem/commit/4af33d0d4b56bcb02da8cdcd9babce8b09550088))

## [0.12.0](https://github.com/krisarmstrong/stem/compare/v0.11.0...v0.12.0) (2026-05-18)


### Features

* **ui:** lift primitive kit, add command palette, polish dark mode ([#206](https://github.com/krisarmstrong/stem/issues/206)) ([b4339de](https://github.com/krisarmstrong/stem/commit/b4339dee8b13f0bdec1db10b30a4309b238cfe49))

## [0.11.0](https://github.com/krisarmstrong/stem/compare/v0.10.0...v0.11.0) (2026-05-18)


### Features

* **make:** add capability-aware dev-run target ([#197](https://github.com/krisarmstrong/stem/issues/197)) ([ba3f344](https://github.com/krisarmstrong/stem/commit/ba3f344711064fe12a8dd5e21d0aa2aeca385eb6))
* product favicons + drop per-file copyright headers (SPDX for Go) ([#198](https://github.com/krisarmstrong/stem/issues/198)) ([faef765](https://github.com/krisarmstrong/stem/commit/faef765944195980af4c398dea22541cc0a0aedf))


### Bug Fixes

* **ci:** race detector needs C dataplane deps + serialize SSE tests ([#199](https://github.com/krisarmstrong/stem/issues/199)) ([34fad0d](https://github.com/krisarmstrong/stem/commit/34fad0d5337e9b1dc03315599d39c7dd4087d483))
* **tests:** gate remaining measure tests under -short ([#201](https://github.com/krisarmstrong/stem/issues/201)) ([b0fc1be](https://github.com/krisarmstrong/stem/commit/b0fc1be9382e540c9ae252445de392db22e7a696))
* **tests:** make race detector pass on Linux + CGO ([#200](https://github.com/krisarmstrong/stem/issues/200)) ([23cb945](https://github.com/krisarmstrong/stem/commit/23cb9458dd5328361591743b2ccb1de468308597))

## [0.10.0](https://github.com/krisarmstrong/stem/compare/v0.9.12...v0.10.0) (2026-05-18)


### Features

* **ui:** comprehensive tooltip parity — add ~42 tooltips for icon-only buttons + complex actions ([5a9ef39](https://github.com/krisarmstrong/stem/commit/5a9ef39aa0482871c77bd3cdecb612cb6d81927e))
* **ui:** phase A router + sidebar architecture (multi-page) ([207129b](https://github.com/krisarmstrong/stem/commit/207129b802ebe8212d281ad29033bc9f01647b1c))
* **ui:** port useTheme hook from seed for cross-repo parity ([a6d7494](https://github.com/krisarmstrong/stem/commit/a6d74945029ed4a9efc69d68edac5a013e29b2dd))


### Bug Fixes

* **ci:** rename status import to statusColor to avoid noShadow lint ([da4d3d9](https://github.com/krisarmstrong/stem/commit/da4d3d9de1535eb94d7c030e6352f5ce8c703c8d))
* **ci:** suppress biome noBarrelFile on intentional theme barrel ([ee76bd3](https://github.com/krisarmstrong/stem/commit/ee76bd3ac7de18181a02386e1d30f38f39078b38))

## [0.9.12](https://github.com/krisarmstrong/stem/compare/v0.9.11...v0.9.12) (2026-05-18)


### Bug Fixes

* **api:** update fs.Sub subdir to "ui" to match embed glob ([058d44f](https://github.com/krisarmstrong/stem/commit/058d44fdf297cb15b689eb3c5329260b98526460))
* **ci:** auto-trigger release-please on CI completion (was manual-only) ([5334db2](https://github.com/krisarmstrong/stem/commit/5334db21fa76875e2a7ded4a24e14a8a52f31147))
* **ci:** bump Dockerfile go-build to golang:1.26-bookworm ([032a37e](https://github.com/krisarmstrong/stem/commit/032a37e2d50e3d774469132756532ee783eaae38))
* **ci:** correct artifact path + Docker [@locales](https://github.com/locales) copy ([b4902e4](https://github.com/krisarmstrong/stem/commit/b4902e4ac2ae194aa06925c48fab173c33f74804))
* **metrics:** serialize tests that share Prometheus counter labels ([3e413bc](https://github.com/krisarmstrong/stem/commit/3e413bc196564221a31f5a4ced920cc446623e15))

## [0.9.11](https://github.com/krisarmstrong/stem/compare/v0.9.10...v0.9.11) (2026-05-14)


### Bug Fixes

* **build:** expose linux feature APIs for c23 ([ef93e2a](https://github.com/krisarmstrong/stem/commit/ef93e2ad74b7080d8a30e0e334c776bb7e0593d6))
* **ci:** align container and license validation ([655c917](https://github.com/krisarmstrong/stem/commit/655c9171e8194e45c76d2a499a07353c638942e7))
* **ci:** allow gitleaks to inspect pull requests ([cd5728a](https://github.com/krisarmstrong/stem/commit/cd5728a6ccf84af1c460a518186e8df59f1c15cd))
* **ci:** allow MPL npm dependencies ([5b03f31](https://github.com/krisarmstrong/stem/commit/5b03f3139d72c6a18b6dd8efe202221c9c07821f))
* **ci:** build browser test server without cgo ([46d3a3b](https://github.com/krisarmstrong/stem/commit/46d3a3ba31a1bdd77d1fbc434f42f6b9f4767242))
* **ci:** build stem native library with clang ([59f46a0](https://github.com/krisarmstrong/stem/commit/59f46a0fa7d6bef2a24e6f5558b27fd03b2c15ca))
* **ci:** build stem native test dependencies ([dfb6d45](https://github.com/krisarmstrong/stem/commit/dfb6d45d0128dfc2f31aa38347dd4fddeb0e2818))
* **ci:** fetch full history for security scans ([655c135](https://github.com/krisarmstrong/stem/commit/655c135c05b9d7c025cc1138bbd1f3826932acb9))
* **ci:** handle missing dataplane contexts ([8736134](https://github.com/krisarmstrong/stem/commit/8736134b10b1a8a23a23d9b2007bad41ed7dac2f))
* **ci:** keep stem analysis advisory ([74f779e](https://github.com/krisarmstrong/stem/commit/74f779e0de00fa7bd4c2fef92f0bed0cce4347ac))
* **ci:** link native dataplane tests ([b6da226](https://github.com/krisarmstrong/stem/commit/b6da22688638460abb5b2279024cfcf1b00793b8))
* **ci:** repair buildpacks project metadata ([cdcb63f](https://github.com/krisarmstrong/stem/commit/cdcb63f4965cc080cae68daa7b9be0fd7d0033f0))
* **ci:** repair label sync workflow ([7acb464](https://github.com/krisarmstrong/stem/commit/7acb4647a4eb80d138f01a10a5a3b113bebaae40))
* **ci:** report stem analyzer findings ([d726b50](https://github.com/krisarmstrong/stem/commit/d726b501d973ee8fbf1bda2975d9ed13ff7feb48))
* **ci:** resolve stem workflow blockers ([314785d](https://github.com/krisarmstrong/stem/commit/314785d6c3f3a0f763e3758b3ba64fffdddf50c5))
* **ci:** restore stem validation pipeline ([c1a26b2](https://github.com/krisarmstrong/stem/commit/c1a26b20afce1f59e5a0b694d263d62860b1c41f))
* **ci:** run stub unit tests without race ([6272714](https://github.com/krisarmstrong/stem/commit/62727147bada8993d1ce1682e64925c09aee02b6))
* **ci:** run stem intel macos release on current runner ([7f9d234](https://github.com/krisarmstrong/stem/commit/7f9d23427a7a4466b8626f6b6d8ee76179df6f10))
* **ci:** satisfy servicetest lint ([ec275df](https://github.com/krisarmstrong/stem/commit/ec275df79aa63360ee069f492469d13c6633fc70))
* **ci:** scope stem container and license checks ([d267154](https://github.com/krisarmstrong/stem/commit/d2671547ae280830d09777768d5635d58721dfd6))
* **ci:** scope stem e2e smoke suite ([4ce2153](https://github.com/krisarmstrong/stem/commit/4ce2153966bff419ad4fb47f75edbd336db2c9a9))
* **ci:** skip stem docker publish without dockerfile ([a5a9deb](https://github.com/krisarmstrong/stem/commit/a5a9deb1064f7ee462c400b3e3138918940e2a20))
* **ci:** split native compile from unit tests ([f1f8c82](https://github.com/krisarmstrong/stem/commit/f1f8c82c6be3026e969a8917cffc075841eafeba))
* **ci:** stabilize automated validation ([76209fa](https://github.com/krisarmstrong/stem/commit/76209faef490df7baa09d161222ec7fc5da838e8))
* **ci:** stabilize stem browser smoke gate ([7dc7655](https://github.com/krisarmstrong/stem/commit/7dc765542a92fcd6465aa1f483e19aadea440ab1))
* **ci:** start stem web server in browser jobs ([2c9f44b](https://github.com/krisarmstrong/stem/commit/2c9f44b0c29dc60aaf97345a781a9748355defac))
* **ci:** use compatible labeler action ([99c9c57](https://github.com/krisarmstrong/stem/commit/99c9c57eab8ee28c0a69d6a1570046cd6b49c596))
* **ci:** use hosted node setup in container workflow ([9023b15](https://github.com/krisarmstrong/stem/commit/9023b15e74f79c4d929145aaca4dd1067da8b718))
* **ci:** use labeler yaml format ([8d68517](https://github.com/krisarmstrong/stem/commit/8d6851793528dd8862dd6c5bd9fde29866b485b2))
* **security:** scope generated TLS certificate writes ([83f6cef](https://github.com/krisarmstrong/stem/commit/83f6cef51e216a8c2a9b7c6e713fc064541de697))

## [Unreleased]

## [0.1.13] - 2026-01-04

### Changed

- Standardize branding to use "The Stem" in CLI and documentation headings.

## [0.1.12] - 2026-01-04

### Added

- Wire RFC 2889, RFC 6349, Y.1731, MEF, TSN, and custom stream configs into the dataplane wrapper.

### Changed

- Route Measure, TrafficGen, ServiceTest, and Certify executors through the dataplane API.
- Update module status documentation to reflect implemented test execution.

## [0.1.11] - 2026-01-04

### Changed

- Document the SSE-based UI transport for real-time updates.

## [0.1.10] - 2026-01-04

### Added

- Document current API with a Target API vNext section.

### Fixed

- Avoid inline error handling in writeJSON to satisfy lint rules.

### Changed

- Allow golangci-lint parallel runners in Makefile.

## [0.1.0] - 2025-12-30

### Added

- Initial project structure
- Module-oriented architecture (Benchmark, ServiceTest, TrafficGen, Measure, Certify)
- Reflector mode (Tier 1)
- RFC 2544 test support (throughput, latency, frame loss, back-to-back)
- ITU-T Y.1564 service activation testing
- CLI interface with `stem` binary
- WebUI with React/TypeScript
- TUI dashboard
- License management system (Tier 1/2/3)
- Go 1.25+ backend
- C23 dataplane with AF_PACKET support
- Biome linting for TypeScript
- golangci-lint for Go

### Infrastructure

- Makefile build system
- Development documentation
- CLAUDE.md for AI-assisted development

---

For detailed commit history, see: https://github.com/krisarmstrong/stem/commits/main
