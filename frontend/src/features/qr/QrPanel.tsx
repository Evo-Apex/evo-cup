import { useEffect, useMemo, useRef, useState } from "react";
import { Copy, Download, Search } from "lucide-react";
import { QRCodeSVG } from "qrcode.react";
import { toast } from "sonner";

import { Card, CardContent, CardHeader, CardTitle } from "@/components/ui/card";
import { Button } from "@/components/ui/button";
import { Input, Label, Select } from "@/components/ui/form";
import { cn } from "@/lib/utils";
import { BRAND_EVO_CUP } from "@/lib/brand";
import type { TournamentView } from "@/lib/types";
import { LOGO_AREA_LIMIT, QR_PRESETS, buildQrTarget, logoAreaRatio } from "./qr-target";

/**
 * 波 P116：二维码生成面板（纯前端，零后端）。
 *
 * 左边选「扫完去哪」——预设页面地图 + 赛事选择器 + 自定义 URL；
 * 右边出码与导出——QRCodeSVG 矢量渲染，PNG 走 SVG→canvas 栅格化，SVG 直接序列化。
 * 打印场景的三条硬规矩都在 qr-target.ts 与设计文档 §5：marginSize 显式 4（静默区）、
 * logo 自动升 H、反色实时警告。
 */

/** EVO CUP 品牌标（补一刀：原先误取 BRAND_APEXNEXUS 的 A 标，爸爸扫出来对的）。 */
const LOGO_SRC = BRAND_EVO_CUP.logo;
const PREVIEW_SIZE = 232;
const EXPORT_SIZES = [512, 1024, 2048];

const STATUS_LABEL: Record<string, string> = {
  draft: "筹备中",
  registering: "报名中",
  checkin: "签到中",
  ongoing: "进行中",
  finished: "已结束",
  settled: "已结算",
  cancelled: "已取消",
};

/** #rrggbb 相对亮度（反色判定用，粗粒度够了）。 */
function luminance(hex: string): number {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex.trim());
  if (!m) return 0.5;
  const n = parseInt(m[1], 16);
  return (0.2126 * ((n >> 16) & 255) + 0.7152 * ((n >> 8) & 255) + 0.0722 * (n & 255)) / 255;
}

function serializeSvg(node: SVGSVGElement): string {
  // React 渲染的 <svg> 未必带 xmlns——Image 解码 data:URI 时没有命名空间直接白图。
  const doc = new DOMParser().parseFromString(node.outerHTML, "image/svg+xml");
  const svg = doc.documentElement;
  svg.setAttribute("xmlns", "http://www.w3.org/2000/svg");
  return new XMLSerializer().serializeToString(svg);
}

function download(blob: Blob, name: string) {
  const a = document.createElement("a");
  a.href = URL.createObjectURL(blob);
  a.download = name;
  a.click();
  URL.revokeObjectURL(a.href);
}

export interface QrPanelProps {
  tournaments?: TournamentView[];
  /** 深链 /admin/qr?t=<slug>：赛事行按钮跳进来时预填。 */
  initialSlug?: string;
}

export function QrPanel({ tournaments = [], initialSlug = "" }: QrPanelProps) {
  const [base, setBase] = useState(() =>
    typeof window !== "undefined" ? window.location.origin : "https://evo.apexcup.xyz",
  );
  const [preset, setPreset] = useState(initialSlug ? "tournament" : "tournaments");
  const [slug, setSlug] = useState(initialSlug);
  const [custom, setCustom] = useState("");
  const [search, setSearch] = useState("");
  const [utm, setUtm] = useState(false);
  const [campaign, setCampaign] = useState("");
  const [level, setLevel] = useState<"L" | "M" | "Q" | "H">("M");
  const [margin, setMargin] = useState(4);
  const [fg, setFg] = useState("#06070a");
  const [bg, setBg] = useState("#ffffff");
  const [logo, setLogo] = useState(false);
  const [logoPct, setLogoPct] = useState(18);
  const [exportSize, setExportSize] = useState(1024);

  // logo 转 dataURL：预览同源无所谓，导出 SVG 时相对路径会丢——统一吃 dataURL。
  const [logoDataUrl, setLogoDataUrl] = useState<string>("");
  useEffect(() => {
    let alive = true;
    fetch(LOGO_SRC)
      .then((r) => (r.ok ? r.blob() : Promise.reject(new Error())))
      .then((b) => {
        const fr = new FileReader();
        fr.onload = () => alive && setLogoDataUrl(String(fr.result));
        fr.readAsDataURL(b);
      })
      .catch(() => setLogoDataUrl(LOGO_SRC)); // 转不了就退回同源路径，预览仍对
    return () => {
      alive = false;
    };
  }, []);

  const target = useMemo(
    () => buildQrTarget({ preset, slug, custom, base, utm, campaign }),
    [preset, slug, custom, base, utm, campaign],
  );

  const groups = useMemo(() => {
    const map = new Map<string, typeof QR_PRESETS>();
    for (const p of QR_PRESETS) {
      if (!map.has(p.group)) map.set(p.group, []);
      map.get(p.group)!.push(p);
    }
    return [...map.entries()];
  }, []);

  const rows = useMemo(() => {
    const q = search.trim().toLowerCase();
    const sorted = [...tournaments].sort((a, b) =>
      (a.status === "registering" ? 0 : 1) - (b.status === "registering" ? 0 : 1),
    );
    return (q ? sorted.filter((t) => (t.title + " " + t.slug).toLowerCase().includes(q)) : sorted).slice(0, 60);
  }, [tournaments, search]);

  const effectiveLevel = logo ? "H" : level;
  const inverted = luminance(fg) > luminance(bg) + 0.04;
  const logoTooBig = logo && logoAreaRatio(logoPct) > LOGO_AREA_LIMIT;

  const label =
    (preset === "tournament" && rows.find((t) => t.slug === slug)?.title) ||
    QR_PRESETS.find((p) => p.key === preset)?.label ||
    "自定义页面";

  const svgRef = useRef<SVGSVGElement>(null);

  const exportPng = async () => {
    if (!svgRef.current || !target.url) return;
    const svg = serializeSvg(svgRef.current);
    const img = new Image();
    img.src = "data:image/svg+xml;charset=utf-8," + encodeURIComponent(svg);
    try {
      await img.decode();
    } catch {
      toast.error("SVG 栅格化失败，换 SVG 导出或重试");
      return;
    }
    const canvas = document.createElement("canvas");
    canvas.width = exportSize;
    canvas.height = exportSize;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.fillStyle = bg;
    ctx.fillRect(0, 0, exportSize, exportSize);
    ctx.drawImage(img, 0, 0, exportSize, exportSize);
    canvas.toBlob((blob) => {
      if (!blob) return toast.error("PNG 生成失败");
      download(blob, `evo-qr-${preset === "tournament" ? slug || "tournament" : preset}-${exportSize}.png`);
      toast.success(`PNG ${exportSize}px 已下载`);
    }, "image/png");
  };

  const exportSvg = () => {
    if (!svgRef.current || !target.url) return;
    download(
      new Blob([serializeSvg(svgRef.current)], { type: "image/svg+xml;charset=utf-8" }),
      `evo-qr-${preset === "tournament" ? slug || "tournament" : preset}.svg`,
    );
    toast.success("SVG 已下载（打印用这个，无限分辨率）");
  };

  const copy = async (text: string, what: string) => {
    try {
      await navigator.clipboard.writeText(text);
      toast.success(`${what}已复制`);
    } catch {
      toast.error("复制失败，手动选吧");
    }
  };

  return (
    <div className="grid gap-4 lg:grid-cols-[minmax(0,440px)_minmax(0,1fr)]">
      {/* ---------------- 左：链接源 ---------------- */}
      <Card>
        <CardHeader>
          <CardTitle>链接源 · 扫完去哪</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="space-y-1.5">
            <Label>站点基地址</Label>
            <Input value={base} onChange={(e) => setBase(e.target.value)} placeholder="https://evo.apexcup.xyz" />
            <p className="text-[12px] text-muted">在生产后台打开就是生产域名；本地开发想出生产码就改这里。</p>
          </div>

          <div className="space-y-1.5">
            <Label>页面</Label>
            <Select value={preset} onChange={(e) => setPreset(e.target.value)}>
              {groups.map(([group, items]) => (
                <optgroup key={group} label={group}>
                  {items.map((p) => (
                    <option key={p.key} value={p.key}>
                      {p.label}
                      {p.note ? `（${p.note}）` : ""}
                    </option>
                  ))}
                </optgroup>
              ))}
              <option value="custom">自定义 URL…</option>
            </Select>
          </div>

          {preset === "tournament" ? (
            <div className="space-y-1.5">
              <Label>选择赛事</Label>
              <div className="relative">
                <Search className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted" />
                <Input
                  className="pl-8"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                  placeholder="搜标题 / slug"
                />
              </div>
              <div className="max-h-56 space-y-1 overflow-y-auto rounded-md border border-line/70 p-1">
                {rows.length === 0 ? (
                  <p className="px-2 py-3 text-center text-[12px] text-muted">没有匹配的赛事</p>
                ) : (
                  rows.map((t) => (
                    <button
                      key={t.id}
                      type="button"
                      onClick={() => setSlug(t.slug)}
                      className={cn(
                        "flex w-full items-center justify-between gap-2 rounded px-2.5 py-1.5 text-left text-[13px] transition-colors",
                        slug === t.slug ? "bg-ember/15 text-white" : "hover:bg-white/5",
                      )}
                    >
                      <span className="min-w-0 truncate">{t.title}</span>
                      <span className="flex shrink-0 items-center gap-1.5 font-mono text-[11px] text-muted">
                        {STATUS_LABEL[t.status] ?? t.status}
                        <span className="max-w-[110px] truncate">/{t.slug}</span>
                      </span>
                    </button>
                  ))
                )}
              </div>
            </div>
          ) : null}

          {preset === "custom" ? (
            <div className="space-y-1.5">
              <Label>自定义 URL</Label>
              <Input
                value={custom}
                onChange={(e) => setCustom(e.target.value)}
                placeholder="https://… 或 /news/hello"
              />
              <p className="text-[12px] text-muted">http(s) 绝对地址，或 / 开头走站内路径；别的一律不进码。</p>
            </div>
          ) : null}

          <div className="space-y-2 border-t border-line/70 pt-3">
            <label className="flex items-center gap-2 text-[13px]">
              <input
                type="checkbox"
                checked={utm}
                onChange={(e) => setUtm(e.target.checked)}
                className="h-3.5 w-3.5 accent-[#ff4d36]"
              />
              带 utm 追踪
              <span className="text-[12px] text-muted">utm_source=qr · 站点分析里能看出扫码来的量</span>
            </label>
            {utm ? (
              <Input value={campaign} onChange={(e) => setCampaign(e.target.value)} placeholder="utm_campaign（缺省按赛事/页面推）" />
            ) : null}
          </div>
        </CardContent>
      </Card>

      {/* ---------------- 右：预览与导出 ---------------- */}
      <Card>
        <CardHeader>
          <CardTitle>预览与导出</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <div className="flex flex-col items-center gap-3 rounded-lg border border-line/70 bg-black/25 p-6">
            <div className="rounded-xl p-5" style={{ backgroundColor: bg }}>
              <QRCodeSVG
                ref={svgRef}
                value={target.url ?? ""}
                size={PREVIEW_SIZE}
                level={effectiveLevel}
                marginSize={margin}
                bgColor={bg}
                fgColor={fg}
                imageSettings={
                  logo && logoDataUrl
                    ? {
                        src: logoDataUrl,
                        excavate: true,
                        width: Math.round((PREVIEW_SIZE * logoPct) / 100),
                        height: Math.round((PREVIEW_SIZE * logoPct) / 100),
                      }
                    : undefined
                }
              />
            </div>
            {target.url ? (
              <p className="max-w-full break-all text-center font-mono text-[12px] text-muted">{target.url}</p>
            ) : (
              <p className="text-center text-[13px] text-ember">{target.error ?? "填完链接源就能出码"}</p>
            )}
            {inverted || logoTooBig ? (
              <div className="space-y-1 text-center text-[12px] text-amber-300/90">
                {inverted ? <p>⚠ 浅码深底——部分老扫描器读不出反色码，建议深码浅底或垫白卡。</p> : null}
                {logoTooBig ? <p>⚠ logo 快盖住定位角了（面积限 22%），缩一点。</p> : null}
              </div>
            ) : null}
          </div>

          <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
            <div className="space-y-1.5">
              <Label>导出尺寸</Label>
              <Select value={exportSize} onChange={(e) => setExportSize(Number(e.target.value))}>
                {EXPORT_SIZES.map((s) => (
                  <option key={s} value={s}>
                    PNG {s}px{s >= 2048 ? "（打印）" : ""}
                  </option>
                ))}
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label>容错等级{logo ? "（logo 开 → H）" : ""}</Label>
              <Select value={effectiveLevel} disabled={logo} onChange={(e) => setLevel(e.target.value as never)}>
                {["L", "M", "Q", "H"].map((l) => (
                  <option key={l} value={l}>
                    {l}（{l === "L" ? 7 : l === "M" ? 15 : l === "Q" ? 25 : 30}% 可恢复）
                  </option>
                ))}
              </Select>
            </div>
            <div className="space-y-1.5">
              <Label>静默区（模块数）</Label>
              <Input type="number" min={0} max={8} value={margin} onChange={(e) => setMargin(Number(e.target.value))} />
            </div>
            <div className="space-y-1.5">
              <Label>前景 / 背景</Label>
              <div className="flex items-center gap-2">
                <input type="color" value={fg} onChange={(e) => setFg(e.target.value)} className="h-8 w-12 cursor-pointer rounded border border-line/70 bg-transparent" />
                <input type="color" value={bg} onChange={(e) => setBg(e.target.value)} className="h-8 w-12 cursor-pointer rounded border border-line/70 bg-transparent" />
              </div>
            </div>
          </div>

          <div className="space-y-1.5">
            <label className="flex items-center gap-2 text-[13px]">
              <input type="checkbox" checked={logo} onChange={(e) => setLogo(e.target.checked)} className="h-3.5 w-3.5 accent-[#ff4d36]" />
              中心放 EVO CUP logo
              <span className="text-[12px] text-muted">容错自动升 H，挖除填充</span>
            </label>
            {logo ? (
              <div className="flex items-center gap-3">
                <input
                  type="range"
                  min={10}
                  max={40}
                  value={logoPct}
                  onChange={(e) => setLogoPct(Number(e.target.value))}
                  className="w-48 accent-[#ff4d36]"
                />
                <span className="font-mono text-[12px] text-muted">
                  边长 {logoPct}% · 面积 {(logoAreaRatio(logoPct) * 100).toFixed(1)}%
                </span>
              </div>
            ) : null}
          </div>

          <div className="flex flex-wrap items-center gap-2 border-t border-line/70 pt-3">
            <Button onClick={exportPng} disabled={!target.url}>
              <Download className="h-3.5 w-3.5" /> 下载 PNG
            </Button>
            <Button variant="secondary" onClick={exportSvg} disabled={!target.url}>
              <Download className="h-3.5 w-3.5" /> 下载 SVG（打印）
            </Button>
            <Button variant="ghost" onClick={() => copy(target.url ?? "", "链接")} disabled={!target.url}>
              <Copy className="h-3.5 w-3.5" /> 复制链接
            </Button>
            <Button
              variant="ghost"
              onClick={() => copy(`**${label}**\n${target.url ?? ""}`, "文案")}
              disabled={!target.url}
            >
              <Copy className="h-3.5 w-3.5" /> 复制文案
            </Button>
            <span className="ml-auto text-[12px] text-muted">扫码矩阵：微信 / 系统相机 / iOS 各扫一遍再收口</span>
          </div>
        </CardContent>
      </Card>
    </div>
  );
}

export default QrPanel;