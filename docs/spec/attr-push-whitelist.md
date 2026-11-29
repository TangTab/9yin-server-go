# 官服 S2C 0x10 属性帧可推面白名单

> 由官服抓包统计生成（2026-11-29，生成脚本 `tmp/attraudit/capture13.py` + `gen_whitelist.py`，不入仓）。
>
> 数据来源：16 份官服抓包（7071 / 7072 / 7074 / 7112 / 7114 / 8031 / 8032 线，属性表同为官服 2433 项）里全部 S2C 0x10 属性帧，逐帧解出 {属性号, 值}，按各抓包自己的 0x09 表换算成属性名后合并。
>
> **口径**：「出现过」＝官服确实这样推过，可以照推；「没出现」≠ 官服不推——只是这些抓包覆盖的角色与场景里没有那类加成。未知号按设计书裁决不下发，等有样本再补进本表。
>
> 机读表：`internal/attrdef/push_whitelist.txt`（只有「玩家自己对象」一节，`attrdef.Pushable` 内嵌使用）。

目标对象分类：**玩家**＝玩家自己的场景对象；**视图**＝视图行帧（帧头 x 字节 = 1，背包 / 内功书 / 经脉等记录行）；**其它**＝NPC、掉落物等场景对象。一个属性可以同时发给多种对象（如 `State`、`InParry`）。

| 节 | 属性种数 | 属性项（帧内出现次数） |
|---|---|---|
| 发给玩家自己对象的属性 | 335 | 14341 |
| 只出现在视图行帧的属性 | 36 | 1291 |
| 只出现在其它场景对象上的属性 | 3 | 4 |

---

## 一、发给玩家自己对象的属性

战斗与生存相关的排前（★），其余按帧数降序。

| 属性 | 线型 | 抓包数 | 玩家帧 | 视图帧 | 其它帧 | 值样本 |
|---|---|---|---|---|---|---|
| ★ `InParry` | 3 | 8 | 426 | 0 | 318 | 1 / 0 |
| ★ `HP` | 3 | 8 | 439 | 0 | 0 | 97 / 28285 / 28123 |
| ★ `ParryUpSpeedAdd` | 3 | 7 | 431 | 0 | 0 | 10 / -93 / -1 |
| ★ `RunSpeedAdd` | 5 | 7 | 431 | 0 | 0 | 0.6 / -2.13 / -2.73 |
| ★ `InManualParry` | 3 | 6 | 418 | 0 | 0 | 1 / 0 |
| ★ `MoveSpeed` | 5 | 12 | 398 | 0 | 0 | 3.9 / 4.5 / 1.77 |
| ★ `CurSkillID` | 7 | 3 | 203 | 0 | 184 | str[14] / str[1] / str[13] |
| ★ `CurSkillTarget` | 9 | 5 | 113 | 0 | 205 | obj |
| ★ `BufferInfo4` | 7 | 5 | 298 | 0 | 1 | str[1] / str[27] / str[25] |
| ★ `HitHP` | 3 | 8 | 288 | 0 | 0 | 97 / 28285 / 28204 |
| ★ `SP` | 3 | 2 | 279 | 0 | 0 | 2 / 4 / 6 |
| ★ `ParryValue` | 3 | 5 | 277 | 0 | 0 | 72 / 67 / 68 |
| ★ `ParryRatio` | 3 | 11 | 224 | 0 | 0 | 100 / 93 / 94 |
| ★ `MP` | 3 | 6 | 190 | 0 | 0 | 55 / 10238 / 10338 |
| ★ `HitHPRatio` | 3 | 12 | 154 | 0 | 0 | 100 / 74 / 99 |
| ★ `LogicState` | 1 | 9 | 49 | 0 | 104 | 0 / 2 / 102 |
| ★ `UnderWaterModifySpeed` | 5 | 11 | 129 | 0 | 0 | 1.0 |
| ★ `BufferInfo2` | 7 | 6 | 107 | 0 | 1 | str[1] / str[26] / str[27] |
| ★ `BufferInfo3` | 7 | 6 | 93 | 0 | 1 | str[1] / str[26] / str[27] |
| ★ `QingGongPoint` | 3 | 6 | 78 | 0 | 0 | 150 / 160 / 165 |
| ★ `CantParry` | 3 | 2 | 52 | 0 | 0 | 1 / 0 |
| ★ `MaxMPAdd` | 3 | 10 | 36 | 0 | 0 | 6355 / 29 / 10 |
| ★ `GJQingGongPoint` | 3 | 4 | 35 | 0 | 0 | 10 / 5 / 15 |
| ★ `MaxHPAdd` | 3 | 9 | 35 | 0 | 0 | 24125 / 131 / 40 |
| ★ `PhyDef` | 3 | 11 | 34 | 0 | 0 | 18 / 7448 / 12 |
| ★ `JumpTimes` | 1 | 4 | 33 | 0 | 0 | 1 / 0 |
| ★ `MaxSP` | 3 | 11 | 32 | 0 | 0 | 50 / 130 / 80 |
| ★ `MaxHP` | 3 | 11 | 29 | 0 | 0 | 97 / 4160 / 131 |
| ★ `BufferInfo5` | 7 | 1 | 28 | 0 | 0 | str[34] / str[1] / str[36] |
| ★ `MeleePower` | 3 | 11 | 28 | 0 | 0 | 3 / 344 / 6 |
| ★ `PhyVa` | 3 | 11 | 28 | 0 | 0 | 3 / 344 / 6 |
| ★ `StrAdd` | 3 | 10 | 21 | 7 | 0 | 2 / 341 / 3 |
| ★ `CurSkillCanNoLimit` | 1 | 3 | 26 | 0 | 1 | 0 / 1 |
| ★ `JumpSpeed` | 5 | 10 | 25 | 0 | 0 | 5.5 / 7.0 |
| ★ `MaxHits` | 3 | 1 | 24 | 0 | 0 | 1 / 2 / 3 |
| ★ `DexAdd` | 3 | 10 | 16 | 7 | 0 | 2 / 160 / 302 |
| ★ `StaAdd` | 3 | 10 | 16 | 7 | 0 | 3 / 483 / 4 |
| ★ `IngAdd` | 3 | 10 | 15 | 6 | 0 | 2 / 931 / 3 |
| ★ `MaxParry` | 3 | 11 | 21 | 0 | 0 | 72 / 10372 / 160 |
| ★ `PhyHit` | 3 | 11 | 20 | 0 | 0 | 3 / 163 / 5 |
| ★ `ShotPower` | 3 | 11 | 20 | 0 | 0 | 3 / 163 / 5 |
| ★ `MagicHitAdd` | 3 | 7 | 19 | 0 | 0 | 314 / 4 / 0 |
| ★ `MagicPower` | 3 | 11 | 19 | 0 | 0 | 3 / 934 / 6 |
| ★ `MaxMP` | 3 | 11 | 19 | 0 | 0 | 55 / 4033 / 69 |
| ★ `PhyHitAdd` | 3 | 7 | 19 | 0 | 0 | 182 / 4 / 0 |
| ★ `StiDefAdd` | 3 | 7 | 19 | 0 | 0 | 9 / 13 / 0 |
| ★ `VaDef` | 3 | 11 | 19 | 0 | 0 | 2 / 243 / 4 |
| ★ `VaDefAdd` | 3 | 7 | 19 | 0 | 0 | 164 / 7 / 0 |
| ★ `PhyDamageMul` | 5 | 11 | 12 | 6 | 0 | 1.0 / 1.1 |
| ★ `ParryUpSpeed` | 3 | 11 | 17 | 0 | 0 | 1 / 104 / 2 |
| ★ `HPUpSpeed` | 3 | 11 | 16 | 0 | 0 | 3 / 44 / 4 |
| ★ `MagicHit` | 3 | 11 | 16 | 0 | 0 | 3 / 257 / 5 |
| ★ `MagicVa` | 3 | 11 | 16 | 0 | 0 | 3 / 257 / 5 |
| ★ `SpiAdd` | 3 | 10 | 12 | 4 | 0 | 2 / 254 / 302 |
| ★ `YinLevel` | 3 | 10 | 16 | 0 | 0 | 1 / 1089 / 2 |
| ★ `BufferInfo1` | 7 | 10 | 13 | 0 | 2 | str[24] / str[1] / str[26] |
| ★ `HPResumeMul` | 5 | 11 | 14 | 0 | 0 | 1.0 / 101.0 |
| ★ `MPResumeMul` | 5 | 11 | 14 | 0 | 0 | 1.0 / 6.0 |
| ★ `MPUpSpeed` | 3 | 11 | 14 | 0 | 0 | 3 / 43 / 18 |
| ★ `MinMagicDef` | 3 | 11 | 14 | 0 | 0 | 1 / 51 / 61 |
| ★ `HPResumeOnceMul` | 5 | 11 | 12 | 0 | 0 | 1.0 |
| ★ `JujDamageMul` | 5 | 11 | 12 | 0 | 0 | 1.0 |
| ★ `MPResumeOnceMul` | 5 | 11 | 12 | 0 | 0 | 1.0 |
| ★ `MasDamageMul` | 5 | 11 | 12 | 0 | 0 | 1.0 |
| ★ `NegDamageMul` | 5 | 11 | 12 | 0 | 0 | 1.0 |
| ★ `StiDamageMul` | 5 | 11 | 12 | 0 | 0 | 1.0 |
| ★ `AdvancedFastfallDist` | 5 | 10 | 11 | 0 | 0 | 40.0 |
| ★ `AdvancedFastfallSpeed` | 5 | 10 | 11 | 0 | 0 | 30.0 |
| ★ `AdvancedGlideSpeed` | 5 | 10 | 11 | 0 | 0 | 5.0 |
| ★ `AdvancedJumpSpeed` | 5 | 10 | 11 | 0 | 0 | 23.0 |
| ★ `AirRushDist` | 5 | 10 | 11 | 0 | 0 | 12.0 |
| ★ `AirRushSpeed` | 5 | 10 | 11 | 0 | 0 | 15.0 |
| ★ `ClimbSpeed` | 5 | 10 | 11 | 0 | 0 | 7.5 |
| ★ `DriftJumpSpeed` | 5 | 10 | 11 | 0 | 0 | 6.0 |
| ★ `DriftSpeed` | 5 | 10 | 11 | 0 | 0 | 7.5 |
| ★ `Gravity` | 5 | 10 | 11 | 0 | 0 | 9.8 |
| ★ `HPHeartSpeed` | 3 | 10 | 11 | 0 | 0 | 5000 |
| ★ `LandRushDist` | 5 | 10 | 11 | 0 | 0 | 6.5 |
| ★ `LandRushSpeed` | 5 | 10 | 11 | 0 | 0 | 25.0 |
| ★ `MPHeartSpeed` | 3 | 10 | 11 | 0 | 0 | 5000 |
| ★ `MagicParryDamRes` | 5 | 10 | 11 | 0 | 0 | 50.0 |
| ★ `MaxGJQingGongPoint` | 3 | 10 | 11 | 0 | 0 | 150 |
| ★ `MaxParryAdd` | 3 | 5 | 11 | 0 | 0 | 9486 / 110 / 0 |
| ★ `MaxQingGongPoint` | 3 | 10 | 11 | 0 | 0 | 150 |
| ★ `MinMagicDefAdd` | 3 | 5 | 11 | 0 | 0 | 802 / 25 / 0 |
| ★ `PhyParryDamRes` | 5 | 10 | 11 | 0 | 0 | 50.0 |
| ★ `RunSpeed` | 5 | 10 | 11 | 0 | 0 | 3.9 |
| ★ `SndJumpSpeed` | 5 | 10 | 11 | 0 | 0 | 6.0 |
| ★ `ThdJumpSpeed` | 5 | 10 | 11 | 0 | 0 | 6.0 |
| ★ `UnderSandSpeed` | 5 | 10 | 11 | 0 | 0 | 5.8 |
| ★ `UnderWaterSpeed` | 5 | 10 | 11 | 0 | 0 | 10.0 |
| ★ `WalkSpeed` | 5 | 10 | 11 | 0 | 0 | 1.281 |
| ★ `WaterRushDist` | 5 | 10 | 11 | 0 | 0 | 6.5 |
| ★ `WaterRushSpeed` | 5 | 10 | 11 | 0 | 0 | 25.0 |
| ★ `CurNeiGongWuXing` | 3 | 9 | 10 | 0 | 0 | 6 |
| ★ `PowerLevel` | 3 | 4 | 8 | 0 | 0 | 1 / 2 / 7 |
| ★ `AIPhyParryAdd` | 5 | 4 | 7 | 0 | 0 | 1.0 / 11.0 / 2.0 |
| ★ `MinShotDamage` | 3 | 7 | 7 | 0 | 0 | 4 / 1 |
| ★ `MinMeleeDamage` | 3 | 5 | 5 | 0 | 0 | 280 / 3 |
| ★ `AIPhyDefAdd` | 3 | 4 | 4 | 0 | 0 | 480 |
| ★ `CurIsAirSkill` | 1 | 2 | 2 | 0 | 2 | 2 / 0 / 4 |
| ★ `AIJujDefAdd` | 3 | 3 | 3 | 0 | 0 | 32 |
| ★ `AIMagicDefAdd` | 3 | 3 | 3 | 0 | 0 | 456 |
| ★ `AIMagicParryAdd` | 5 | 3 | 3 | 0 | 0 | 30.0 |
| ★ `AIStiDefAdd` | 3 | 3 | 3 | 0 | 0 | 9 |
| ★ `AirRushDistAdd` | 5 | 3 | 3 | 0 | 0 | 5.0 |
| ★ `CurNeiGong` | 7 | 3 | 3 | 0 | 0 | str[10] |
| ★ `DriftJumpSpeedAdd` | 5 | 3 | 3 | 0 | 0 | 3.0 |
| ★ `HPUpSpeedAdd` | 3 | 3 | 3 | 0 | 0 | 38 |
| ★ `JujDefAdd` | 3 | 3 | 3 | 0 | 0 | 235 |
| ★ `JujFinalDamageAdd` | 3 | 3 | 3 | 0 | 0 | 144 |
| ★ `MPHeartSpeedAdd` | 3 | 3 | 3 | 0 | 0 | -350 |
| ★ `MPUpSpeedAdd` | 3 | 3 | 3 | 0 | 0 | 57 |
| ★ `MagicParryDamResAdd` | 5 | 3 | 3 | 0 | 0 | 25.0 |
| ★ `MagicPowerAdd` | 3 | 3 | 3 | 0 | 0 | 206 |
| ★ `MagicVaAdd` | 3 | 3 | 3 | 0 | 0 | 288 |
| ★ `MagicVaDamageAdd` | 5 | 3 | 3 | 0 | 0 | 30.0 |
| ★ `MagicVaProbAdd` | 5 | 3 | 3 | 0 | 0 | 4.0 |
| ★ `MasDefAdd` | 3 | 3 | 3 | 0 | 0 | 9 |
| ★ `MaxQingGongPointAdd` | 3 | 3 | 3 | 0 | 0 | 15 |
| ★ `MaxWuJiPoint` | 3 | 3 | 3 | 0 | 0 | 95 |
| ★ `MeleePowerAdd` | 3 | 3 | 3 | 0 | 0 | 247 |
| ★ `NegDefAdd` | 3 | 3 | 3 | 0 | 0 | 510 |
| ★ `PIPhyDefAdd` | 5 | 3 | 3 | 0 | 0 | 2.0 |
| ★ `PhyFinalDamageAdd` | 3 | 3 | 3 | 0 | 0 | 1344 |
| ★ `PhyParryDamResAdd` | 5 | 3 | 3 | 0 | 0 | 9.0 |
| ★ `PhyVaAdd` | 3 | 3 | 3 | 0 | 0 | 110 |
| ★ `ShotPowerAdd` | 3 | 3 | 3 | 0 | 0 | 181 |
| ★ `SndJumpSpeedAdd` | 5 | 3 | 3 | 0 | 0 | 4.8 |
| ★ `StiFinalDamageAdd` | 3 | 3 | 3 | 0 | 0 | 128 |
| ★ `TaijiLevel` | 3 | 3 | 3 | 0 | 0 | 299 |
| ★ `ThdJumpSpeedAdd` | 5 | 3 | 3 | 0 | 0 | 3.0 |
| ★ `VaDamageDefAdd` | 5 | 3 | 3 | 0 | 0 | 76.0 |
| ★ `WuJiPoint` | 3 | 3 | 3 | 0 | 0 | 81 |
| ★ `YangLevel` | 3 | 3 | 3 | 0 | 0 | 623 |
| ★ `PhyDefAdd` | 3 | 1 | 2 | 0 | 0 | 1000 / 0 |
| ★ `AIEffect` | 7 | 1 | 1 | 0 | 0 | str[1] |
| `State` | 7 | 11 | 130 | 0 | 3392 | str[5] / str[6] / str[12] |
| `HPRatio` | 3 | 12 | 325 | 0 | 0 | 100 / 74 / 99 |
| `CurFillValue` | 3 | 6 | 71 | 168 | 0 | 353148 / 380440 / 172 |
| `AutoSelectObject` | 9 | 9 | 201 | 0 | 0 | obj |
| `MPRatio` | 3 | 12 | 177 | 0 | 0 | 100 / 98 / 99 |
| `LastObject` | 9 | 9 | 176 | 0 | 0 | obj |
| `FP` | 3 | 2 | 150 | 0 | 0 | 2 / 4 / 8 |
| `Faculty` | 3 | 10 | 123 | 0 | 0 | 140 / 114872142 / 115118132 |
| `LiveGroove_5` | 3 | 13 | 94 | 0 | 0 | 1000 / 800 / 32800 |
| `TotalFillValue` | 3 | 8 | 11 | 59 | 0 | 750 / 20100 / 10528 |
| `FightData` | 4 | 13 | 66 | 0 | 0 | 26097623285 / 33600661739 / 433506461821 |
| `HoldFaculty` | 3 | 10 | 66 | 0 | 0 | 60 / 1765906 / 1879455 |
| `CantMove` | 1 | 5 | 56 | 0 | 1 | 1 / 2 / 0 |
| `ZhenQiDayLast` | 3 | 8 | 52 | 0 | 0 | 100000 / 89040 / 90709 |
| `LastNGAttackNpc` | 7 | 1 | 51 | 0 | 0 | str[15] / str[14] |
| `LiveGroove_4` | 3 | 8 | 49 | 0 | 0 | 15000 / 0 / 1000 |
| `FinishFreshmanRecStr` | 7 | 7 | 44 | 0 | 2 | str[47] / str[204] / str[205] |
| `ZhenQiDayValue` | 3 | 4 | 42 | 0 | 0 | 151 / 2 / 3 |
| `CurMaxFaculty` | 3 | 6 | 41 | 0 | 0 | 140 / 68268 / 68408 |
| `CapitalType1` | 4 | 6 | 37 | 0 | 1 | 100000 / 945286 / 36940 |
| `TodayCapitalLeave1` | 4 | 8 | 37 | 0 | 0 | 360000 / 350000 / 349940 |
| `LiveGroove_3` | 3 | 7 | 36 | 0 | 0 | 10000 / 0 / 1000 |
| `LiveGroove_2` | 3 | 7 | 34 | 0 | 0 | 5000 / 0 / 1000 |
| `DropHeightPub` | 5 | 11 | 32 | 0 | 0 | 10.0 / 24.0 / 14.0 |
| `LiveGroove_1` | 3 | 7 | 30 | 0 | 0 | 5000 / 0 / 1000 |
| `Sat` | 3 | 5 | 28 | 0 | 1 | 149 / 140 / 138 |
| `RelaxationPoint` | 3 | 3 | 28 | 0 | 0 | 1000 / 2000 / 3000 |
| `WeekRP` | 3 | 3 | 28 | 0 | 0 | 1000 / 2000 / 3000 |
| `Type` | 1 | 10 | 11 | 14 | 0 | 2 / 8 |
| `LastDodge` | 5 | 2 | 24 | 0 | 0 | 10.0 / 17.5 / 24.4608 |
| `LastAttackerNpc` | 7 | 2 | 23 | 0 | 0 | str[15] / str[14] / str[18] |
| `VisualPlayers` | 2 | 12 | 22 | 0 | 0 | 80 / 210 |
| `CantBeAttack` | 1 | 4 | 20 | 0 | 1 | 1 / 0 |
| `Dodge` | 3 | 11 | 20 | 0 | 0 | 3 / 163 / 5 |
| `GroupID` | 3 | 11 | 20 | 0 | 0 | -1 / 117440826 / 108 |
| `LastOffLineTime` | 6 | 13 | 18 | 0 | 2 | 46353.9042 / 46353.9452 / 46353.9463 |
| `LastParryTime` | 4 | 2 | 20 | 0 | 0 | 1795366511 / 1795521225 / 1795521229 |
| `Cloth` | 7 | 10 | 19 | 0 | 0 | str[33] / str[38] |
| `Pants` | 7 | 10 | 19 | 0 | 0 | str[33] / str[38] |
| `AssistantValue` | 3 | 5 | 18 | 0 | 0 | 20 / 0 / 10 |
| `LastChuShiTime` | 3 | 10 | 18 | 0 | 0 | 11 / 0 |
| `QteType` | 3 | 1 | 18 | 0 | 0 | 3 / 0 |
| `ShiTu_WeekIncFacultyDate` | 2 | 10 | 18 | 0 | 0 | 47 / 0 / 45 |
| `ZQPLValue` | 3 | 12 | 18 | 0 | 0 | 100000 / 89040 / 2673440 |
| `FacultyState` | 3 | 3 | 17 | 0 | 0 | 2 / 0 |
| `FacultyStyle` | 3 | 3 | 17 | 0 | 0 | 1 / 0 / 2 |
| `Shoes` | 7 | 10 | 17 | 0 | 0 | str[33] / str[38] |
| `KarmaUpperLimit` | 3 | 6 | 16 | 0 | 0 | 500000 / 499400 / 498800 |
| `OffLineTime` | 6 | 9 | 16 | 0 | 0 | 0.02 / 0.0017 / 21.5583 |
| `ActCostSuiYin` | 3 | 1 | 15 | 0 | 0 | 1430 / 2860 / 4290 |
| `ActionSpeed` | 5 | 10 | 15 | 0 | 0 | 1.0 / 0.1 |
| `CantAttack` | 1 | 4 | 14 | 0 | 0 | 1 / 0 |
| `CantUseQingGong` | 1 | 4 | 14 | 0 | 0 | 1 / 0 |
| `Mount` | 7 | 1 | 14 | 0 | 0 | str[20] / str[1] |
| `MountFallAttribute` | 5 | 1 | 14 | 0 | 0 | 18.0 / 0.0 |
| `MountJumpSpeed` | 5 | 1 | 14 | 0 | 0 | 7.0 / 0.0 |
| `MountRunSpeed` | 5 | 1 | 14 | 0 | 0 | 10.5 / 0.0 |
| `MountSwimSpeed` | 5 | 1 | 14 | 0 | 0 | 7.0 / 0.0 |
| `NewRideID` | 3 | 1 | 14 | 0 | 0 | 9513 / 0 |
| `TeamFacultyValue` | 3 | 5 | 14 | 0 | 0 | 80000 / 79190 / 78380 |
| `IsGuildCaptain` | 3 | 12 | 13 | 0 | 0 | 1 |
| `AccountIDPlaysnail` | 3 | 11 | 12 | 0 | 0 | 545998016 / 415016589 |
| `AutoTrace` | 3 | 11 | 12 | 0 | 0 | 1 |
| `LevelTitle` | 7 | 10 | 12 | 0 | 0 | str[9] |
| `ModifySkillLockTime` | 3 | 11 | 12 | 0 | 0 | 200 |
| `ProRefreshFlag` | 3 | 11 | 12 | 0 | 0 | 1 |
| `SafeLoginFlag` | 3 | 11 | 12 | 0 | 0 | 1 / 7 / 2 |
| `ARushRange` | 5 | 10 | 11 | 0 | 0 | 8.0 |
| `CurLevel` | 3 | 6 | 11 | 0 | 0 | 8 / 2 / 1 |
| `GRushRange` | 5 | 10 | 11 | 0 | 0 | 5.0 |
| `Hat` | 7 | 10 | 11 | 0 | 0 | str[24] / str[39] |
| `InSuperTransMode` | 1 | 10 | 11 | 0 | 0 | 1 |
| `InteractStatus` | 4 | 10 | 11 | 0 | 0 | -1 |
| `MaxFaculty` | 3 | 10 | 11 | 0 | 0 | 2000000000 |
| `WRushRange` | 5 | 10 | 11 | 0 | 0 | 8.0 |
| `IsMobileIDBind` | 1 | 9 | 10 | 0 | 0 | 1 |
| `LastGenDate` | 3 | 9 | 10 | 0 | 0 | 46352 / 46341 / 46349 |
| `LastWGAttackNpc` | 7 | 2 | 9 | 0 | 0 | str[14] / str[15] / str[11] |
| `LastWGHit` | 5 | 2 | 9 | 0 | 0 | 100.0 / 90.0 / 81.6667 |
| `OnTransToolState` | 1 | 2 | 9 | 0 | 0 | 1 / 2 / 0 |
| `CanntOperator` | 3 | 6 | 7 | 0 | 1 | 1 / 0 |
| `CantBeSkillLocked` | 1 | 1 | 8 | 0 | 0 | 1 / 0 |
| `CantBeSkillMustLocked` | 1 | 1 | 8 | 0 | 0 | 1 / 0 |
| `Ene` | 3 | 2 | 8 | 0 | 0 | 52 / 58 / 64 |
| `PauseSkill` | 7 | 2 | 8 | 0 | 0 | str[13] / str[1] / str[12] |
| `ResumeEne` | 3 | 2 | 8 | 0 | 0 | 58 / 52 / 46 |
| `TeamFacultyLast` | 3 | 1 | 8 | 0 | 0 | 15190 / 14380 / 13070 |
| `LastGenSceneID` | 3 | 5 | 6 | 0 | 1 | 309 / 9 / 291 |
| `MaxShotDamage` | 3 | 7 | 7 | 0 | 0 | 4 / 1 |
| `RelivePositon` | 7 | 5 | 7 | 0 | 0 | str[46] / str[52] / str[53] |
| `SingleState` | 3 | 5 | 7 | 0 | 0 | 1 / 0 |
| `CurBreathState` | 3 | 6 | 6 | 0 | 0 | 0 |
| `LastLoginDate` | 6 | 6 | 6 | 0 | 0 | 46353.0 / 46342.0 / 46350.0 |
| `LinkObj` | 9 | 2 | 6 | 0 | 0 | obj |
| `LoginActivityData` | 4 | 6 | 6 | 0 | 0 | 1795786919 / 1795790462 / 1794836419 |
| `LoginActivityTimes` | 3 | 6 | 6 | 0 | 0 | 1 / 13 / 2 |
| `MountRunSpeedAdd` | 5 | 1 | 6 | 0 | 0 | 5.25 / 11.55 / 10.5 |
| `ZhenQiDayTime` | 3 | 6 | 6 | 0 | 0 | 46353 / 46342 / 46350 |
| `HelpStepID` | 7 | 4 | 5 | 0 | 0 | str[15] / str[11] / str[12] |
| `LastDecCharacterDate` | 6 | 5 | 5 | 0 | 0 | 46353.0 / 46350.0 / 46349.0 |
| `LiveSpeedPower` | 3 | 4 | 5 | 0 | 0 | 7 / 25 / 0 |
| `MaxMeleeDamage` | 3 | 5 | 5 | 0 | 0 | 307 / 5 |
| `School` | 7 | 4 | 1 | 4 | 0 | str[6] / str[15] |
| `ShiTu_End` | 4 | 5 | 5 | 0 | 0 | 1795968000 / 1795363200 |
| `ShiTu_Start` | 4 | 5 | 5 | 0 | 0 | 1795363200 / 1794758400 |
| `ActDayValueLast` | 3 | 4 | 4 | 0 | 0 | 4500000 / 2500000 / 3500000 |
| `ActDayValueMax` | 3 | 4 | 4 | 0 | 0 | 4500000 / 2500000 / 3500000 |
| `ActionSet` | 7 | 4 | 4 | 0 | 0 | str[3] |
| `ActivitySpaFaculty` | 3 | 4 | 4 | 0 | 0 | 85000 |
| `AvatarCount` | 3 | 4 | 4 | 0 | 0 | 1 |
| `BalanceGrowCurLv` | 3 | 4 | 4 | 0 | 0 | 1 |
| `BornServerGameStep` | 3 | 4 | 4 | 0 | 0 | 61 / 45 / 55 |
| `ChaHillCycle` | 3 | 4 | 4 | 0 | 0 | 6 / 3 / 1 |
| `ClashProtectTime` | 3 | 4 | 4 | 0 | 0 | 31 |
| `CrossRecruitMainFormFlag` | 1 | 4 | 4 | 0 | 0 | 1 |
| `CurHomeInOutType` | 3 | 4 | 4 | 0 | 0 | -1 |
| `CurPlaceList` | 7 | 2 | 4 | 0 | 0 | str[2] / str[1] |
| `DigTreasureTime` | 3 | 4 | 4 | 0 | 0 | 500 |
| `ExtTeamFacultyValue` | 3 | 4 | 4 | 0 | 0 | 80000 |
| `FamousNeiGongName` | 8 | 4 | 4 | 0 | 0 | str[24] |
| `FestivalVersionID` | 7 | 4 | 4 | 0 | 0 | str[18] |
| `FillSpeed` | 3 | 3 | 3 | 0 | 1 | 172 / 180 |
| `GuildHomePointCount` | 3 | 4 | 4 | 0 | 0 | 1 |
| `GuildKillLevel` | 3 | 4 | 4 | 0 | 0 | 1 |
| `HHCompassDayDigTimes` | 3 | 4 | 4 | 0 | 0 | 2 |
| `HireFixCount` | 3 | 4 | 4 | 0 | 0 | 1 |
| `HireJianghuCount` | 3 | 4 | 4 | 0 | 0 | 5 |
| `HomePointCount` | 3 | 4 | 4 | 0 | 0 | 3 |
| `JJGGCompassDayDigTimes` | 3 | 4 | 4 | 0 | 0 | 4 |
| `JJGGHCTransCrossLeftTime` | 3 | 4 | 4 | 0 | 0 | 10 |
| `JJGGHCTransLeftTime` | 3 | 4 | 4 | 0 | 0 | 3 |
| `JiangHuHomePointCount` | 3 | 4 | 4 | 0 | 0 | 1 |
| `JingMaiTotalLevel` | 3 | 4 | 4 | 0 | 0 | 16 / 14 / 21 |
| `JobShareCostCheck` | 3 | 4 | 4 | 0 | 0 | 1 |
| `JoinQuestion` | 3 | 4 | 4 | 0 | 0 | -1 |
| `LastTeamFacultyData` | 3 | 4 | 4 | 0 | 0 | 46353 / 46349 |
| `LeiTaiRandomCount` | 3 | 4 | 4 | 0 | 0 | 999999 |
| `NormalProtectTime` | 3 | 4 | 4 | 0 | 0 | 1 |
| `RevengeFinallyTime` | 4 | 4 | 4 | 0 | 0 | 13437977424938 / 13437977426784 / 13437977403410 |
| `RevengeIntegral` | 3 | 4 | 4 | 0 | 0 | 8000 |
| `SceneSchoolTaskSWLevel` | 3 | 4 | 4 | 0 | 0 | 1 |
| `SchoolHomePointCount` | 3 | 4 | 4 | 0 | 0 | 1 |
| `ShmPoints` | 3 | 4 | 4 | 0 | 0 | 1000 |
| `ShmSeasonMonth` | 3 | 4 | 4 | 0 | 0 | 11 |
| `ShortcutKey` | 7 | 3 | 4 | 0 | 0 | str[649] / str[659] |
| `Stamina` | 3 | 4 | 4 | 0 | 0 | 120 |
| `TBLevel` | 3 | 4 | 4 | 0 | 0 | 10100 |
| `WarOrderVersion` | 3 | 4 | 4 | 0 | 0 | 14 |
| `Weapon` | 7 | 4 | 4 | 0 | 0 | str[15] / str[11] |
| `XLXFIntegral` | 3 | 4 | 4 | 0 | 0 | 1000 |
| `ZodiacTaskVersion` | 3 | 4 | 4 | 0 | 0 | 1 |
| `cl_log_day` | 3 | 4 | 4 | 0 | 0 | 27 / 23 |
| `cl_log_month` | 3 | 4 | 4 | 0 | 0 | 11 |
| `cl_log_week` | 3 | 4 | 4 | 0 | 0 | 6622 |
| `cl_log_year` | 3 | 4 | 4 | 0 | 0 | 2026 |
| `jmActCount` | 3 | 4 | 4 | 0 | 0 | 3 |
| `DodgeAdd` | 3 | 3 | 3 | 0 | 0 | 109 |
| `DodgeProbAdd` | 5 | 3 | 3 | 0 | 0 | 8.0 |
| `OffLineJobTime` | 6 | 2 | 3 | 0 | 0 | 1.7958 / 0.0 |
| `DrunkLevel` | 3 | 2 | 2 | 0 | 0 | 2 |
| `FacultyName` | 7 | 2 | 2 | 0 | 0 | str[10] |
| `GrowGiftRegisterDay` | 3 | 2 | 2 | 0 | 0 | 1 |
| `GrowHelpEquipmentCurIndex` | 3 | 2 | 2 | 0 | 0 | 1 |
| `GrowHelpTreasureCurIndex` | 3 | 2 | 2 | 0 | 0 | 1 |
| `GrowHelpWawaCurIndex` | 3 | 2 | 2 | 0 | 0 | 1 |
| `GrowHelpWeaponCurIndex` | 3 | 2 | 2 | 0 | 0 | 1 |
| `IsCheckPass` | 1 | 2 | 2 | 0 | 0 | 1 |
| `JobID1` | 3 | 2 | 2 | 0 | 0 | 8 / 11 |
| `JobID2` | 3 | 2 | 2 | 0 | 0 | 13 |
| `JobID3` | 3 | 2 | 2 | 0 | 0 | 7 / 12 |
| `JobID4` | 3 | 2 | 2 | 0 | 0 | 40 / 18 |
| `LastJingMai` | 7 | 2 | 2 | 0 | 0 | str[17] / str[11] |
| `OperateMode` | 3 | 1 | 2 | 0 | 0 | 0 / 1 |
| `ShortcutKey1` | 7 | 2 | 2 | 0 | 0 | str[649] |
| `TeamFacultyState` | 3 | 1 | 2 | 0 | 0 | 1 / 0 |
| `TotalCardPrize` | 3 | 2 | 2 | 0 | 0 | 494 |
| `ActDayValue` | 3 | 1 | 1 | 0 | 0 | 100000 |
| `CurJingMai` | 7 | 1 | 1 | 0 | 0 | str[17] |
| `CurRiderType` | 3 | 1 | 1 | 0 | 0 | 4 |
| `DayActivityValue` | 3 | 1 | 1 | 0 | 0 | 20 |
| `FirstGetKarmaExp` | 3 | 1 | 1 | 0 | 0 | 1 |
| `HasLearnExtSkill` | 1 | 1 | 1 | 0 | 0 | 1 |
| `ItemUseLimit` | 7 | 1 | 1 | 0 | 0 | str[10] |
| `ItemUseLimitNew` | 7 | 1 | 1 | 0 | 0 | str[10] |
| `JobID5` | 3 | 1 | 1 | 0 | 0 | 31 |
| `LastLineTaskSchool` | 3 | 1 | 1 | 0 | 0 | 50003 |
| `LastNGHit` | 5 | 1 | 1 | 0 | 0 | 100.0 |
| `LastWeekRP` | 6 | 1 | 1 | 0 | 0 | 46349.0 |
| `LastWorkDate` | 6 | 1 | 1 | 0 | 0 | 46348.0 |
| `LivePropItemLimit` | 7 | 1 | 1 | 0 | 0 | str[10] |
| `NeigongUseValue` | 3 | 1 | 1 | 0 | 0 | 3 |
| `OffLineState` | 3 | 1 | 1 | 0 | 0 | 0 |
| `OfflineJobId` | 7 | 1 | 1 | 0 | 0 | str[1] |
| `OfflineJobStep` | 3 | 1 | 1 | 0 | 0 | 0 |
| `SelectSchool` | 7 | 1 | 1 | 0 | 0 | str[1] |
| `WarOrderEp` | 3 | 1 | 1 | 0 | 0 | 20 |
| `WeekActivityValue` | 3 | 1 | 1 | 0 | 0 | 20 |
| `WorkCloth` | 7 | 1 | 1 | 0 | 0 | str[1] |

## 二、只出现在视图行帧的属性

记录行的列：背包 / 内功书 / 经脉 / 任务等。

| 属性 | 线型 | 抓包数 | 玩家帧 | 视图帧 | 其它帧 | 值样本 |
|---|---|---|---|---|---|---|
| `StiDamageAdd` | 3 | 3 | 0 | 12 | 0 | 130 / 77 / 59 |
| `JujDamageAdd` | 3 | 3 | 0 | 9 | 0 | 35 / 16 / 4 |
| `LeftTime` | 3 | 6 | 0 | 367 | 0 | 1295816 / 1220193 / 10996 |
| `MaxLevel` | 3 | 4 | 0 | 79 | 0 | 20 / 180 / 216 |
| `LockStatus` | 3 | 4 | 0 | 77 | 0 | 1 / 0 |
| `ConfigID` | 7 | 4 | 0 | 64 | 0 | str[10] / str[11] / str[14] |
| `ItemType` | 3 | 4 | 0 | 64 | 0 | 1002 / 1003 / 2082 |
| `VarPropNo` | 3 | 4 | 0 | 63 | 0 | 110101 / 141001 / 111001 |
| `Level` | 1 | 4 | 0 | 59 | 0 | 1 / 2 / 3 |
| `Amount` | 3 | 2 | 0 | 54 | 0 | 1 / 2 / 59 |
| `BindStatus` | 3 | 5 | 0 | 52 | 0 | 1 |
| `StaticData` | 3 | 4 | 0 | 48 | 0 | 1 / 41 / 11 |
| `Quality` | 1 | 4 | 0 | 43 | 0 | 1 / 6 / 3 |
| `WuXing` | 3 | 4 | 0 | 43 | 0 | 6 / 3 / 5 |
| `CurTargetCount` | 3 | 2 | 0 | 34 | 0 | 1 / 3 / 5 |
| `UniqueID` | 7 | 2 | 0 | 32 | 0 | str[28] |
| `CanUse` | 1 | 2 | 0 | 25 | 0 | 1 |
| `ColorLevel` | 3 | 2 | 0 | 16 | 0 | 4 / 3 |
| `FuncPack` | 3 | 2 | 0 | 16 | 0 | 119 / 8441 / 8425 |
| `LogicPack` | 3 | 2 | 0 | 16 | 0 | 2 / 1 |
| `MaxAmount` | 3 | 2 | 0 | 16 | 0 | 500 / 1 / 2000 |
| `TextureType` | 3 | 2 | 0 | 16 | 0 | 6 |
| `ViewID` | 3 | 2 | 0 | 16 | 0 | 1 / 4 |
| `UseSkillPack` | 3 | 2 | 0 | 12 | 0 | 6278 / 6096 / 4601 |
| `SellPrice1` | 3 | 2 | 0 | 11 | 0 | 1 / 5 |
| `BeginTime` | 4 | 2 | 0 | 10 | 0 | 1795366533 / 1795522311 / 1795522460 |
| `BeginPos` | 2 | 1 | 0 | 8 | 0 | 19 / 55 |
| `EndPos` | 2 | 1 | 0 | 8 | 0 | 36 / 72 |
| `NeiGongLevel` | 3 | 4 | 0 | 8 | 0 | 1 / 2 / 7 |
| `OpenBox` | 3 | 2 | 0 | 6 | 0 | 1 |
| `MaxCount` | 3 | 1 | 0 | 2 | 0 | 1 |
| `CoolDownTime` | 3 | 1 | 0 | 1 | 0 | 2000 |
| `IsMarketItem` | 3 | 1 | 0 | 1 | 0 | 1 |
| `LearnSkillPack` | 3 | 1 | 0 | 1 | 0 | 7202 |
| `SkillMaxLevel` | 3 | 1 | 0 | 1 | 0 | 1 |
| `ValidTime` | 3 | 1 | 0 | 1 | 0 | 1 |

## 三、只出现在其它场景对象上的属性



| 属性 | 线型 | 抓包数 | 玩家帧 | 视图帧 | 其它帧 | 值样本 |
|---|---|---|---|---|---|---|
| `BufferInfo6` | 7 | 1 | 0 | 0 | 1 | str[1] |
| `LastOffLineDate` | 6 | 2 | 0 | 0 | 2 | 46335.0 / 46349.0 |
| `OfflineCharacter` | 3 | 1 | 0 | 0 | 1 | 100 |

---

## 四、这些抓包里没有出现过的战斗属性

协议表里有、设计书 §十 分组里属于战斗面、但上表没有的属性。它们**不是**不可推，只是没有样本：

`Str` `Ing` `Dex` `Spi` `Sta` `StrMul` `IngMul` `DexMul` `SpiMul` `StaMul` `MaxSPAdd` `PhyHitProbAdd` `MagicHitProbAdd` `PhyVaProbAdd` `VaDefProbAdd` `PhyVaDamageAdd` `StiDef` `JujDef` `NegDef` `MasDef` `PhyDefProb` `MinMagicDefProb` `StiDefProb` `JujDefProb` `NegDefProb` `MasDefProb` `PhyDefProbAdd` `MinMagicDefProbAdd` `StiDefProbAdd` `JujDefProbAdd` `NegDefProbAdd` `MasDefProbAdd` `PhyDamageAdd` `NegDamageAdd` `MasDamageAdd` `NegFinalDamageAdd` `MasFinalDamageAdd` `RangeDamageMul` `MeleePowerProbAdd` `ShotPowerProbAdd` `MagicPowerProbAdd` `DamageReduce` `DamageReduceAdd` `AINegDefAdd` `AIMasDefAdd` `PIMagicDefAdd` `AIPhyDef` `AIMagicDef` `AIStiDef` `AIJujDef` `AINegDef` `AIMasDef` `AIPhyParry` `AIMagicParry` `PIMagicDef` `HPResumeOnceAdd` `MPResumeOnceAdd` `HPHeartSpeedAdd` `VaDefProbAdd` `MustLock` `Dead` `Chaos` `MoraleLevel` `AirSkillPoint` `AirAdd`
