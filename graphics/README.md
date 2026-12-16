# Evo Cup 横图

比赛打完，用两份 CSV 出四张图：积分榜、选手 ELO、MVP、冠军。赛前还能出一张参赛名单。都是 1920×1080 和 4K 的横图。

谁来做、用哪个 AI 助手，出的图都一样：版式写死在脚本里，字体、图标、浏览器版本都锁定，AI 只负责放文件、运行、核对。

| 积分榜 | 冠军 |
|---|---|
| ![积分榜](example/示例赛1/标准图/EvoCup_示例赛1_积分榜.png) | ![冠军](example/示例赛1/标准图/EvoCup_示例赛1_冠军.png) |

（图里的队伍、选手、数据都是编的）

## 怎么用

1. 装好 Python 3.10 以上，把这个仓库下载下来
2. 用你的 AI 助手（DeepSeek Harness、Claude Code、Cursor 等）打开 `graphics` 文件夹
3. 对它说：「照 AGENTS.md 做，帮我做赛果图」

它会先问你要赛前 ELO 和两份 CSV。提前准备好会快很多：

- **赛前 ELO**：上一场出图时生成的 `ELO_赛后.csv`。每一场都要留好，下一场靠它接着算
- **两份 CSV**：等所有局都打完，在 Overstat 后台 Organizer → Matches → 这场比赛，点 Overall 旁边的 Export CSV，Team 和 Player 各导出一份，所有列都勾上
- **每一局的 CSV**：有队伍换过替补、有人没打满时才要。同一个页面，每一局旁边也有 Export CSV，选 Player，一局一份
- **MVP**：导播选的选手，加上他在 Evo Cup 官网的头像

不用 AI 也行，照 [AGENTS.md](AGENTS.md) 一步步做就是。

## ELO 怎么算

用 [Evo Evaluator v6.0](../design/Evo_Evaluator_v6.0/docs/)，整场结算一次。几点要知道：

- 没打满的人只算他上过的那几局，所以要每一局的 CSV。实在拿不到，只能把所有人都按打满算，没打满的人会差十几分到几十分，脚本会列出是谁
- 比赛可以有系数（1、1.2、1.4、1.5、2），整场的加减分乘上它，要和网站上这场比赛选的一样。没说就是 1，图上不写
- 「净伤害」按中间值算：Overstat 只有部分局有承伤数据

## 许可

- 代码：和本仓库一样，AGPL-3.0
- 字体：Chakra Petch、Noto Sans SC（思源黑体），SIL OFL 1.1，见 `assets/fonts/`
- 传奇图标：不适用 AGPL，每个文件的许可见 `assets/legends/LICENSE.txt`，传奇形象属于 EA 和 Respawn
- Evo、Evo Cup 的标志：只用在 Evo Cup 的比赛上
