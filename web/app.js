"use strict";
const $ = (s) => document.getElementById(s),
  make = (t, cls, v) => {
    const n = document.createElement(t);
    if (cls) n.className = cls;
    if (v !== undefined) n.textContent = v;
    return n;
  };
const token = location.hash.slice(1) || sessionStorage.getItem("id") || "";
if (location.hash) {
  sessionStorage.setItem("id", token);
  history.replaceState(null, "", "/");
}
let info = {},
  busy = false,
  files = [],
  finished = false,
  connFailures = 0,
  timer,
  waiting = false;
const seen = new Map(),
  thumb = new Map(),
  toFree = new Map();
function toast(v) {
  clearTimeout(timer);
  $("tip").textContent = v;
  $("tip").hidden = false;
  timer = setTimeout(() => ($("tip").hidden = true), 4100);
}
async function call(path, body, headers = {}) {
  const r = await fetch("/api/" + path, {
    method: body === undefined ? "GET" : "POST",
    body,
    headers: { "X-Session": token, ...headers },
    cache: "no-store",
    redirect: "error",
  });
  if (!r.ok) {
    const error = new Error((await r.text()).trim() || "操作失败");
    error.status = r.status;
    throw error;
  }
  return r;
}
function ui(fn) {
  return async (ev) => {
    try {
      await fn(ev);
    } catch (e) {
      toast(e.message === "Failed to fetch" ? "本机程序没有响应，请重新打开" : e.message);
    }
  };
}
function size(b) {
  return b < 1024
    ? b + " B"
    : b < 1048576
      ? (b / 1024).toFixed(1) + " KiB"
      : (b / 1048576).toFixed(1) + " MiB";
}
function stamp() {
  return new Date()
    .toISOString()
    .replace(/[^0-9]/g, "")
    .slice(0, 17);
}
function ready() {
  return info.state === "online";
}
function update() {
  $("send").disabled = busy || !ready() || (!files.length && !$("message").value.length);
  $("send").textContent = busy
    ? "正在传输…"
    : files.length
      ? "发送 " + files.length + " 个文件" + ($("message").value ? "和文字" : "")
      : "发送";
  for (const n of ["drop", "message", "reset", "picker"]) $(n).disabled = busy;
}
function clearFiles() {
  for (let url of thumb.values()) URL.revokeObjectURL(url);
  thumb.clear();
  files = [];
  showFiles();
}
function showFiles() {
  $("files").replaceChildren();
  files.forEach((f, i) => {
    const line = make("div", "file"),
      del = make("button", "quiet", "移除");
    if (f.size < 10 * 1024 * 1024 && imageKind(f)) {
      if (!thumb.has(f)) thumb.set(f, URL.createObjectURL(f));
      const img = make("img");
      img.src = thumb.get(f);
      line.append(img);
    }
    line.append(make("div", "filename", f.name), make("small", "", size(f.size)), del);
    del.onclick = () => {
      if (!busy) {
        files.splice(i, 1);
        if (thumb.has(f)) URL.revokeObjectURL(thumb.get(f));
        thumb.delete(f);
        showFiles();
      }
    };
    $("files").append(line);
  });
  update();
}
function imageKind(f) {
  return /\.(png|jpe?g|webp|gif)$/i.test(f.name) && /^image\/(png|jpeg|webp|gif)$/i.test(f.type);
}
function add(list, clip = false) {
  if (busy || $("desk").hidden) return;
  for (const f of list) {
    if (f.size > 1073741824 || files.length >= 200) {
      toast("部分文件未加入。每个最多 1 GiB，每次最多 200 个。");
      continue;
    }
    files.push(
      clip && f.name === "image.png"
        ? new File([f], "截图-" + stamp() + ".png", { type: f.type })
        : f,
    );
  }
  showFiles();
}
$("drop").onclick = () => $("picker").click();
$("picker").onchange = (e) => {
  add(e.target.files);
  e.target.value = "";
};
document.ondragover = (e) => {
  if (e.dataTransfer.types.includes("Files")) {
    e.preventDefault();
    document.body.classList.toggle("drag", $("drop").contains(e.target));
  }
};
document.ondragleave = (e) => {
  if (!e.relatedTarget) document.body.classList.remove("drag");
};
document.ondrop = (e) => {
  e.preventDefault();
  document.body.classList.remove("drag");
  if (Array.from(e.dataTransfer.items).some((i) => i.webkitGetAsEntry?.()?.isDirectory)) {
    toast("请先将文件夹压缩，再拖进来");
    return;
  }
  if (document.querySelector("dialog[open]") || $("desk").hidden) return;
  if (busy) {
    toast("正在传输，请稍后再拖入");
    return;
  }
  const before = files.length;
  add(e.dataTransfer.files);
  if (ready() && !info.prefs.reviewDrop && $("drop").contains(e.target) && files.length > before) {
    ui(() => sendDraft(before, true))();
  } else if (files.length > before) toast("已加入草稿，点击发送即可");
};
document.onpaste = (e) => {
  if ($("desk").hidden || busy || document.querySelector("dialog[open]") || !e.clipboardData)
    return;
  if (e.clipboardData.files.length) {
    e.preventDefault();
    add(e.clipboardData.files, true);
  } else if (e.target !== $("message")) {
    const msg = e.clipboardData.getData("text/plain");
    if (!msg) return;
    e.preventDefault();
    const m = $("message");
    m.focus();
    m.setRangeText(msg, m.selectionStart, m.selectionEnd, "end");
    update();
  }
};
$("reset").onclick = () => {
  $("message").value = "";
  clearFiles();
};
$("message").oninput = update;
document.onkeydown = (e) => {
  if (
    !e.isComposing &&
    (e.metaKey || e.ctrlKey) &&
    e.key === "Enter" &&
    !document.querySelector("dialog[open]") &&
    !$("desk").hidden
  ) {
    e.preventDefault();
    $("send").click();
  }
};
$("send").onclick = ui(() => sendDraft(0, false));
async function sendDraft(offset, dropOnly) {
  if (busy || !ready()) return;
  const str = dropOnly ? "" : $("message").value,
    blob = new Blob([str], { type: "text/plain" });
  if (blob.size > 4194304) throw new Error("文字超过 4 MiB，请保存成文件发送");
  busy = true;
  update();
  const send = async (data, name, kind) => {
    const headers = { "X-Name": encodeURIComponent(name), "X-Kind": kind };
    try {
      await call("send", data, headers);
    } catch (e) {
      if (e.status !== 502) throw e;
      toast("直连中断，自动通过中继重新发送");
      await call("send", data, { ...headers, "X-Relay-Retry": "1" });
    }
  };
  try {
    if (str) {
      await send(blob, "文字-" + stamp() + ".txt", "text");
      $("message").value = "";
    }
    while (files.length > offset) {
      const f = files[offset];
      await send(f, f.name, imageKind(f) ? "image" : "file");
      files.splice(offset, 1);
      if (thumb.has(f)) URL.revokeObjectURL(thumb.get(f));
      thumb.delete(f);
      showFiles();
    }
    toast("对方已收齐");
  } finally {
    busy = false;
    update();
    poll();
  }
}
async function copy(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    const t = make("textarea");
    t.value = text;
    t.style.position = "fixed";
    t.style.opacity = "0";
    document.body.append(t);
    t.select();
    const ok = document.execCommand("copy");
    t.remove();
    if (!ok) throw new Error("请手动选中内容复制");
  }
  toast("已复制，可以去粘贴了");
}
async function picture(row) {
  const b = await (await call("data/" + row.id)).blob();
  const pic = await createImageBitmap(b);
  try {
    if (pic.width * pic.height > 32e6) throw Error("请先保存大图");
    const el = make("canvas");
    el.width = pic.width;
    el.height = pic.height;
    el.getContext("2d").drawImage(pic, 0, 0);
    return await new Promise((resolve, reject) =>
      el.toBlob((v) => (v ? resolve(v) : reject(Error("请保存图片"))), "image/png"),
    );
  } finally {
    pic.close();
  }
}
function action(box, title, fn) {
  const btn = make("button", "", title);
  btn.onclick = ui(fn);
  box.append(btn);
}
function imageType(row) {
  return { png: "png", jpg: "jpeg", jpeg: "jpeg", gif: "gif", webp: "webp" }[
    row.name.split(".").pop().toLowerCase()
  ];
}
function record(row) {
  const e = make("article", "entry" + (row.sent ? " sent" : "")),
    head = make("div", "meta");
  const ts = new Date(row.stamp).toLocaleTimeString("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
  const status =
    row.status === "moving"
      ? Math.floor((row.done * 100) / Math.max(row.size, 1)) + "%"
      : row.status === "failed"
        ? "未完成"
        : row.sent
          ? "对方已收齐"
          : "已接收";
  head.append(
    make("b", "direction", row.sent ? "发出" : "收到"),
    make("span", "", ts),
    make("span", "", size(row.size)),
    make("span", "end", status),
  );
  e.append(head);
  const actions = make("div", "actions");
  if (row.kind !== "text" || row.status !== "ready" || row.sent)
    e.append(make("strong", "", row.kind === "text" ? "文字消息" : row.name));
  if (row.status === "moving") {
    const bar = make("progress");
    bar.max = Math.max(row.size, 1);
    bar.value = row.done;
    e.append(bar);
  }
  if (!row.sent && row.status === "ready") {
    if (row.kind === "text") {
      const msg = make("p", "", "正在读取…");
      e.append(msg);
      call("data/" + row.id)
        .then((r) => r.text())
        .then((s) => {
          msg.textContent = s.length > 3500 ? s.slice(0, 3500) + "…（复制可获取全文）" : s;
          action(actions, "复制文字", () => copy(s));
        })
        .catch(() => (msg.textContent = "请保存到本机后查看"));
    }
    if (
      row.kind === "image" &&
      row.size <= 16 * 1024 * 1024 &&
      /^(png|jpeg|gif|webp)$/.test(imageType(row))
    ) {
      const img = make("img", "preview");
      img.alt = "";
      e.append(img);
      call("data/" + row.id)
        .then((r) => r.arrayBuffer())
        .then((data) => {
          if (!e.isConnected) return;
          const url = URL.createObjectURL(new Blob([data], { type: "image/" + imageType(row) }));
          toFree.set(row.id, url);
          img.src = url;
        })
        .catch(() => img.remove());
      if (navigator.clipboard?.write && window.ClipboardItem)
        action(actions, "复制图片", async () => {
          try {
            await navigator.clipboard.write([new ClipboardItem({ "image/png": picture(row) })]);
            toast("已复制图片");
          } catch {
            toast("浏览器无法复制这张图片，请点保存");
          }
        });
    }
    const dl = make("a", "", "保存");
    dl.href = "/download/" + row.id;
    dl.download = row.name;
    actions.append(dl);
  }
  e.append(actions);
  return e;
}
function render(rows) {
  const ids = new Set(rows.map((x) => x.id));
  for (const [key, v] of seen)
    if (!ids.has(key)) {
      v.el.remove();
      seen.delete(key);
      if (toFree.has(key)) URL.revokeObjectURL(toFree.get(key));
      toFree.delete(key);
    }
  $("clear").disabled = !rows.some((x) => x.status !== "moving");
  if (!rows.length) {
    if (!$("list").querySelector(".blank"))
      $("list").innerHTML =
        '<div class="blank"><svg viewBox="0 0 24 24"><path d="M3 13 6 4h12l3 9v7H3zm0 0h5l2 3h4l2-3h5"/></svg><h3>这里还没有内容</h3><p>收到的文字和截图可以一键复制</p></div>';
    return;
  }
  $("list").querySelector(".blank")?.remove();
  for (const row of rows.slice().reverse()) {
    const last = seen.get(row.id),
      key = row.done + row.status;
    if (last?.key === key) continue;
    const el = record(row);
    if (last) last.el.replaceWith(el);
    else $("list").prepend(el);
    seen.set(row.id, { el, key });
  }
}
function secret(v) {
  $("secret").textContent = v
    ? [v.slice(0, 5), v.slice(5, 10), v.slice(10, 15), v.slice(15, 20), v.slice(20)].join("-")
    : "";
  $("pairkey").hidden = !v;
  $("show").hidden = !!v || !info.creator || ready();
}
let changing = false;
let command;
function showConfig() {
  if (!command) return;
  const client = $("aiClient").value;
  const config =
    client === "vscode"
      ? { servers: { twinsend: { type: "stdio", ...command } } }
      : { mcpServers: { twinsend: command } };
  $("configText").textContent =
    client === "codex"
      ? "[mcp_servers.twinsend]\ncommand = " +
        JSON.stringify(command.command) +
        '\nargs = ["--mcp"]\ntool_timeout_sec = 135'
      : JSON.stringify(config, null, 2);
}
$("aiSetup").onclick = ui(async () => {
  $("aiMessage").textContent = "";
  $("aiPanel").showModal();
  command = await (await call("config")).json();
  showConfig();
});
$("aiDone").onclick = () => $("aiPanel").close();
$("aiClient").onchange = showConfig;
$("copyConfig").onclick = ui(async () => {
  if (!command) return;
  try {
    await navigator.clipboard.writeText($("configText").textContent);
    $("aiMessage").textContent = "已复制配置。合并后请重启助手。";
  } catch {
    $("aiMessage").textContent = "请手动选中上方配置并复制。";
  }
});
$("quickBox").onclick = $("openBox").onclick = ui(async () => {
  try {
    await call("box", "");
  } catch (e) {
    $("aiMessage").textContent = e.message;
    throw e;
  }
});
for (const key of ["agent", "share"]) $(key).onchange = (e) => setOption(key, e.target.checked);
function agentUI(v) {
  const p = v.prefs,
    linked = p.agent && v.peerShare && ready();
  for (const key of ["agent", "share"]) {
    $(key).checked = !!p[key];
    $(key).disabled = changing;
  }
  $("aiBar").classList.toggle("synced", linked || p.share);
  $("aiState").textContent = linked
    ? p.share
      ? "双向授权"
      : "可访问对端"
    : p.share
      ? "已共享"
      : p.agent
        ? "本机已授权"
        : "未开启";
  $("aiHint").textContent = linked
    ? "可让助手读取对方的文档、取回文件或发送结果。"
    : p.agent
      ? ready()
        ? "请在对方 1.2 及以上版本开启「允许对端访问收发箱」。"
        : "等待对方上线。本机收发箱可用。"
      : p.share
        ? "已允许配对电脑访问此收发箱。此端无需安装助手。"
        : "一端接入助手，帮你从另一台取文件、读截图、发结果。";
  $("aiEvent").textContent = v.agentEvent || "";
  $("quickBox").hidden = !p.agent && !p.share;
  $("aiSetup").textContent = p.agent || p.share ? "管理权限" : "连接助手";
}
function syncUI(v, first) {
  const p = v.prefs;
  const on = p.sync && v.peerSync && ready();
  const hot = v.os === "darwin" ? "⌥ ⌘ K" : "Ctrl + Alt + K";
  $("features").hidden = first;
  agentUI(v);
  if (first) $("aiPanel").close();
  $("clipbar").classList.toggle("synced", on);
  $("syncStatus").textContent = on ? "同步中" : p.sync ? "等待对方" : "已关闭";
  $("clipHint").textContent = !v.clipSupported
    ? "当前系统不支持自动剪贴板"
    : ready() && !v.modern
      ? "对方版本较旧，请两端都更新到 1.1.0 或更高版本。"
      : on
        ? (v.notice ? v.notice + " · " : "") +
          (p.files && v.peerFiles ? "文字、截图和单个文件" : "文字和截图") +
          "，复制后直接在另一端粘贴"
        : p.sync
          ? "请在另一台电脑也开启同步，双方在线后生效。"
          : "开启后，在一台电脑复制文字或截图，在另一台直接粘贴。";
  $("syncToggle").textContent = p.sync ? "暂停同步" : "开启同步";
  $("syncToggle").className = p.sync ? "alt" : "";
  $("syncToggle").disabled = changing || !v.clipSupported;
  $("sync").disabled = !v.clipSupported || changing;
  $("sync").checked = p.sync;
  $("filesOpt").checked = p.files;
  $("filesOpt").disabled = !p.sync || changing;
  $("fileHint").textContent =
    (p.files && !v.peerFiles ? "等待对方也开启。" : "") +
    "单个普通文件最多 32 MiB，支持访达和资源管理器。";
  $("relayOnly").checked = p.relayOnly;
  $("autoDrop").checked = !p.reviewDrop;
  $("dropTitle").textContent =
    ready() && !p.reviewDrop ? "拖到这里，松手即发" : "拖入文件，或点此选择";
  $("dropHint").textContent =
    ready() && !p.reviewDrop ? "点击选择先预览 · 仅发送本次拖入的文件" : "支持多选，确认后发送";
  $("foot").textContent =
    "两端加密" +
    (v.hotkey ? " · " + hot + " 呼出窗口" : "") +
    (first ? " · 剪贴板默认关闭" : on ? " · 正在双向同步剪贴板" : " · 剪贴板未同步");
  $("trayHint").textContent = v.desktop
    ? "关闭窗口后保留在" +
      (v.os === "darwin" ? "菜单栏" : "系统托盘") +
      (v.hotkey ? "，按 " + hot + " 呼出。" : "。快捷键未注册，请点击图标打开。")
    : p.agent || p.share
      ? "AI 授权期间保持运行，请使用退出程序结束。"
      : "页面关闭约 6 分钟后自动退出。";
}
async function setOption(key, value) {
  if (changing) return;
  changing = true;
  $("optionError").textContent = "";
  try {
    if (
      value &&
      key === "sync" &&
      !confirm(
        "同步到已配对的电脑？两端开启后，新复制的文字和截图会自动传给对方并覆盖对方剪贴板，反向也一样。可能包含密码和验证码。设置会保留，关闭窗口仍会同步。",
      )
    )
      return;
    if (
      value &&
      key === "files" &&
      !confirm(
        "双方开启后，在访达或资源管理器复制一个普通文件，就会把整个文件发给对方并放入对方的剪贴板。请先确认两端都是你的设备。",
      )
    )
      return;
    if (
      value &&
      key === "agent" &&
      !confirm(
        "允许本机工具访问此配对的收发箱？助手读取的内容可能发送给模型服务商。设置会保留，可随时关闭。",
      )
    )
      return;
    if (
      value &&
      key === "share" &&
      !confirm(
        "允许配对电脑随时列出、读取和新增本机 AI 收发箱里的文件？共享会在重启后保留，关闭开关可撤销。",
      )
    )
      return;
    await call("options", JSON.stringify({ key, value }));
  } catch (e) {
    $("aiMessage").textContent = e.message;
    $("optionError").textContent = e.message;
    toast(e.message);
  } finally {
    changing = false;
    syncUI(info, info.state === "unpaired");
    poll();
  }
}
$("syncToggle").onclick = () => setOption("sync", !info.prefs.sync);
$("sync").onchange = (e) => setOption("sync", e.target.checked);
$("filesOpt").onchange = (e) => setOption("files", e.target.checked);
$("autoDrop").onchange = (e) => setOption("reviewDrop", !e.target.checked);
$("relayOnly").onchange = (e) => setOption("relayOnly", e.target.checked);

function display(v) {
  info = v;
  const mac = v.os === "darwin",
    first = v.state === "unpaired";
  $("self").textContent = mac ? "macOS" : "Windows";
  $("dest").textContent = "发送到另一台电脑";
  $("shortcut").textContent = mac ? "⌘ + Enter 发送" : "Ctrl + Enter 发送";
  $("paste").textContent = mac ? "⌘ + V 粘贴" : "Ctrl + V 粘贴";
  $("status").textContent = {
    unpaired: "尚未配对",
    dialing: "连接中",
    retry: "正在重连",
    waiting: "等待对方",
    online: v.direct ? "已直连" : "中继已连接",
  }[v.state];
  $("status").className = ready() ? "good" : "";
  $("pair").hidden = !first;
  $("desk").hidden = first;
  $("unpair").hidden = first;
  $("wait").hidden = ready();
  if (first || ready() || !v.creator) secret("");
  $("show").hidden = !$("pairkey").hidden || !v.creator || ready();
  $("waitTitle").textContent =
    v.state === "retry"
      ? "连接中断，正在自动重试"
      : v.creator
        ? "正在等待另一台电脑"
        : "已保存配对码，正在等待另一台电脑";
  $("waitText").textContent =
    v.state === "retry"
      ? "请确认两端能访问同一中继，且都开着程序。"
      : "首次配对后，双方打开程序就会自动连接。请勿将配对码发给别人。";
  syncUI(v, first);
  render(v.items || []);
  update();
}
function stop() {
  finished = true;
  $("settings").close();
  $("pair").hidden = $("desk").hidden = $("tools").hidden = $("note").hidden = true;
  $("status").textContent = "已关闭";
  $("status").className = "";
  $("closed").hidden = false;
  secret("");
  $("message").value = "";
  clearFiles();
  render([]);
  sessionStorage.removeItem("id");
}
async function poll() {
  if (finished || waiting) return;
  waiting = true;
  try {
    const v = await (await call("status")).json();
    if (!finished) display(v);
    connFailures = 0;
  } catch {
    if (++connFailures >= 4 && !finished) {
      $("status").textContent = "本机连接中断";
      $("status").className = "";
      $("send").disabled = true;
      $("closed").hidden = false;
      $("closed").querySelector("h2").textContent = "暂时无法连接本机程序";
      secret("");
    }
  } finally {
    waiting = false;
    if (!connFailures && !finished) $("closed").hidden = true;
  }
}
async function pair(create) {
  const value = create ? "" : $("key").value.trim();
  if (!create && !value) throw new Error("请先输入配对码");
  const key = await (await call("pair", value)).text();
  $("key").value = "";
  await poll();
  if (key && !ready()) secret(key);
}
$("create").onclick = ui(() => pair(true));
$("join").onclick = ui(() => pair(false));
$("key").onkeydown = (e) => {
  if (e.key === "Enter") $("join").click();
};
$("show").onclick = ui(async () => secret(await (await call("show", "")).text()));
$("hide").onclick = () => secret("");
$("copykey").onclick = ui(() => copy($("secret").textContent.replaceAll("-", "")));
$("tools").onclick = () => $("settings").showModal();
$("done").onclick = () => $("settings").close();
$("clear").onclick = ui(async () => {
  if (confirm("清除本机已完成和失败的记录？未保存的收件会删除，已下载的文件不受影响。")) {
    await call("clear", "");
    poll();
  }
});
$("unpair").onclick = ui(async () => {
  if (confirm("解除本机配对并清除临时收件和草稿？另一台电脑需单独解除配对。")) {
    await call("unpair", "");
    $("reset").click();
    $("settings").close();
    poll();
  }
});
$("quit").onclick = ui(async () => {
  if (confirm("确定退出？传输会停止，尚未保存的收件和草稿会删除。")) {
    await call("quit", "");
    stop();
  }
});
poll();
setInterval(poll, 1000);
document.addEventListener("visibilitychange", () => {
  if (!document.hidden) poll();
});
