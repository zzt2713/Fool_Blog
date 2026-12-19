# 壁纸源汇总（PC / 手机）

---

## 电脑（PC）

### uapis（默认源，PC 可见 10 项）

上游基址：`https://uapis.cn/api/v1/random/image?`

| key | 显示名 | 上游完整 URL | 本站代理 URL |
|---|---|---|---|
| `acg` | 动漫（按设备自动） | `https://uapis.cn/api/v1/random/image?category=acg&type=pc` | `/api/wallpaper?device=pc&source=uapis&category=acg` |
| `acg_pc` | 动漫 · 电脑 | `https://uapis.cn/api/v1/random/image?category=acg&type=pc` | `/api/wallpaper?device=pc&source=uapis&category=acg_pc` |
| `anime` | 混合动漫 | `https://uapis.cn/api/v1/random/image?category=anime` | `/api/wallpaper?device=pc&source=uapis&category=anime` |
| `bq` | 表情包 · 随机 | `https://uapis.cn/api/v1/random/image?category=bq` | `/api/wallpaper?device=pc&source=uapis&category=bq` |
| `bq_xiongmao` | 表情包 · 熊猫 | `https://uapis.cn/api/v1/random/image?category=bq&type=xiongmao` | `/api/wallpaper?device=pc&source=uapis&category=bq_xiongmao` |
| `bq_maomao` | 表情包 · 猫猫 | `https://uapis.cn/api/v1/random/image?category=bq&type=maomao` | `/api/wallpaper?device=pc&source=uapis&category=bq_maomao` |
| `bq_ikun` | 表情包 · ikun | `https://uapis.cn/api/v1/random/image?category=bq&type=ikun` | `/api/wallpaper?device=pc&source=uapis&category=bq_ikun` |
| `furry` | 福瑞 · 随机 | `https://uapis.cn/api/v1/random/image?category=furry` | `/api/wallpaper?device=pc&source=uapis&category=furry` |
| `furry_z4k` | 福瑞 · z4k | `https://uapis.cn/api/v1/random/image?category=furry&type=z4k` | `/api/wallpaper?device=pc&source=uapis&category=furry_z4k` |
| `furry_4k` | 福瑞 · 4k | `https://uapis.cn/api/v1/random/image?category=furry&type=4k` | `/api/wallpaper?device=pc&source=uapis&category=furry_4k` |

PC 上 `acg_mb`（动漫 · 手机）会被前端隐藏。

### loliapi

| 上游完整 URL | 本站代理 URL |
|---|---|
| `https://www.loliapi.com/acg/pc/` | `/api/wallpaper?device=pc&source=loliapi` |

### alcy

| 上游完整 URL | 本站代理 URL |
|---|---|
| `https://t.alcy.cc/pc` | `/api/wallpaper?device=pc&source=alcy` |

---

## 手机（Mobile）

### uapis（默认源，手机可见 10 项）

上游基址：`https://uapis.cn/api/v1/random/image?`

| key | 显示名 | 上游完整 URL | 本站代理 URL |
|---|---|---|---|
| `acg` | 动漫（按设备自动） | `https://uapis.cn/api/v1/random/image?category=acg&type=mb` | `/api/wallpaper?device=mb&source=uapis&category=acg` |
| `acg_mb` | 动漫 · 手机 | `https://uapis.cn/api/v1/random/image?category=acg&type=mb` | `/api/wallpaper?device=mb&source=uapis&category=acg_mb` |
| `anime` | 混合动漫 | `https://uapis.cn/api/v1/random/image?category=anime` | `/api/wallpaper?device=mb&source=uapis&category=anime` |
| `bq` | 表情包 · 随机 | `https://uapis.cn/api/v1/random/image?category=bq` | `/api/wallpaper?device=mb&source=uapis&category=bq` |
| `bq_xiongmao` | 表情包 · 熊猫 | `https://uapis.cn/api/v1/random/image?category=bq&type=xiongmao` | `/api/wallpaper?device=mb&source=uapis&category=bq_xiongmao` |
| `bq_maomao` | 表情包 · 猫猫 | `https://uapis.cn/api/v1/random/image?category=bq&type=maomao` | `/api/wallpaper?device=mb&source=uapis&category=bq_maomao` |
| `bq_ikun` | 表情包 · ikun | `https://uapis.cn/api/v1/random/image?category=bq&type=ikun` | `/api/wallpaper?device=mb&source=uapis&category=bq_ikun` |
| `furry` | 福瑞 · 随机 | `https://uapis.cn/api/v1/random/image?category=furry` | `/api/wallpaper?device=mb&source=uapis&category=furry` |
| `furry_z4k` | 福瑞 · z4k | `https://uapis.cn/api/v1/random/image?category=furry&type=z4k` | `/api/wallpaper?device=mb&source=uapis&category=furry_z4k` |
| `furry_4k` | 福瑞 · 4k | `https://uapis.cn/api/v1/random/image?category=furry&type=4k` | `/api/wallpaper?device=mb&source=uapis&category=furry_4k` |

说明：`anime / bq* / furry*` 不区分设备，`device` 参数对上游无影响；手机上 `acg_pc`（动漫 · 电脑）会被前端隐藏。

### loliapi

| 上游完整 URL | 本站代理 URL |
|---|---|
| `https://www.loliapi.com/acg/pe/` | `/api/wallpaper?device=mb&source=loliapi` |

### alcy

| 上游完整 URL | 本站代理 URL |
|---|---|
| `https://t.alcy.cc/mp` | `/api/wallpaper?device=mb&source=alcy` |

---

## 两端共用（非随机源）

| 类型 | 地址 / 说明 |
|---|---|
| 自定义直链 | 任意 `http(s)://...jpg/png/webp` 或站内 `/...`，存 `localStorage`，仅本浏览器生效 |
| 本地图片 | 上传后经 `compressImage` 转 dataURL，存 `localStorage`，仅本浏览器生效 |
| config 默认 | `https://www.loliapi.com/acg/pc/`（`config.example.yaml` 的 `wallpaper.api`），仅参与「壁纸是否启用」判断，实际取图不走它 |
