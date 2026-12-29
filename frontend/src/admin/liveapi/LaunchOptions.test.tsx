import { renderToStaticMarkup } from "react-dom/server";
import { describe, expect, it } from "vitest";
import { LaunchLine, LaunchOptions, launchText } from "./LaunchOptions";

const url = "wss://cup.example.invalid:443/liveapi/v1/synthetic_value-01";
const args = '+cl_liveapi_enabled 1 +cl_liveapi_use_protobuf 0 +cl_liveapi_ws_servers "' + url + '"';
const onCopied = () => {
  throw new Error("渲染时不能触发复制");
};

describe("一次性 Apex 启动项", () => {
  it("默认选中完整启动项，但不会将真实地址或启动项渲染到页面", () => {
    const html = renderToStaticMarkup(<LaunchOptions url={url} onCopied={onCopied} />);
    expect(html).toContain('aria-pressed="true">完整启动项');
    expect(html).toContain('aria-pressed="false">仅地址');
    expect(html).toContain("复制完整启动项");
    expect(html).toContain("显示并全选");
    expect(html).not.toContain("cup.example.invalid");
    expect(html).not.toContain("synthetic_value-01");
    expect(html).not.toContain("+cl_liveapi_");
    expect(html).not.toContain("<input");
  });

  it("完整参数只包含云端地址，保留端口、路径和引号；仅地址不增加其他字符", () => {
    expect(launchText(url, "args")).toBe(args);
    expect(launchText(url, "url")).toBe(url);
  });

  it.each(["args", "url"] as const)("%s 显示时才挂载完整的单行只读内容，隐藏后卸载", (scope) => {
    const render = (visible: boolean) =>
      renderToStaticMarkup(<LaunchLine url={url} scope={scope} visible={visible} onCopied={onCopied} />);
    const html = render(true);
    expect(html).toContain('type="text"');
    expect(html).toContain("readOnly");
    expect(html).toContain('autoComplete="off"');
    expect(html).toContain('value="' + (scope === "args" ? args.replaceAll('"', "&quot;") : url) + '"');
    expect(html).not.toMatch(/[\r\n]/);
    const hidden = render(false);
    expect(hidden).not.toContain("<input");
    expect(hidden).not.toContain("synthetic_value-01");
  });
});
