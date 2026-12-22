"use strict";
const $ = (s) => document.getElementById(s),
  make = (t, cls, v) => {
    const n = document.createElement(t);
    if (cls) n.className = cls;
    if (v !== undefined) n.textContent = v;
    return n;
  };
// Only native shells implement this small, fixed set of window actions.
const panel = window.webkit?.messageHandlers?.twinPanel || window.chrome?.webview;
if (panel) {
  $("pin").hidden = false;
  $("pin").onclick = () => {
    const on = $("pin").getAttribute("aria-pressed") !== "true";
    panel.postMessage(on ? "pin" : "unpin");
    $("pin").setAttribute("aria-pressed", String(on));
    $("pin").title = on ? "取消置顶" : "窗口置顶";
    $("pin").querySelector("span").textContent = on ? "已置顶" : "置顶";
  };
}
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
  $("reset").hidden = !files.length && !$("message").value;
  for (const n of ["drop", "message", "reset", "picker", "pasteNow"]) $(n).disabled = busy;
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
  $("message").focus();
}
$("drop").onclick = () => $("picker").click();
$("picker").onchange = (e) => {
  add(e.target.files);
  e.target.value = "";
};
document.ondragover = (e) => {
  if (e.dataTransfer.types.includes("Files")) {
    e.preventDefault();
    document.body.classList.toggle(
      "drag",
      !$("desk").hidden && !document.querySelector("dialog[open]"),
    );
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
  } else {
    const msg = e.clipboardData.getData("text/plain");
    if (!msg) return;
    e.preventDefault();
    insertText(msg);
  }
};
function insertText(msg) {
  const m = $("message");
  m.focus();
  const between =
    m.selectionStart === m.value.length &&
    m.value &&
    !m.value.endsWith("\n") &&
    !msg.startsWith("\n");
  m.setRangeText((between ? "\n" : "") + msg, m.selectionStart, m.selectionEnd, "end");
  m.scrollTop = m.scrollHeight;
  update();
}
$("pasteNow").onclick = ui(async () => {
  const hint = info.os === "darwin" ? "⌘ V" : "Ctrl V";
  const focus = $("message");
  if (window.webkit?.messageHandlers?.twinPanel) {
    focus.focus();
    panel.postMessage("paste");
    return;
  }
  const start = info.creator;
  try {
    const items = await navigator.clipboard.read();
    const images = [],
      parts = [];
    for (const item of items) {
      const type = item.types.find((t) => /^image\/(png|jpeg|gif|webp)$/.test(t));
      if (type) {
        const blob = await item.getType(type);
        images.push(
          new File([blob], "截图-" + stamp() + "-" + (images.length + 1) + "." + type.slice(6), {
            type,
          }),
        );
      } else if (item.types.includes("text/plain")) {
        parts.push(await (await item.getType("text/plain")).text());
      }
    }
    if (
      busy ||
      finished ||
      $("desk").hidden ||
      start !== info.creator ||
      document.querySelector("dialog[open]")
    )
      return;
    if (images.length) add(images);
    if (parts.length) insertText(parts.join("\n"));
    if (!images.length && !parts.length) toast("未找到文字或图片。文件可直接拖入窗口。");
  } catch {
    focus.focus();
    toast("请按 " + hint + " 粘贴，或把文件拖入窗口。");
  }
});
$("reset").onclick = () => {
  $("message").value = "";
  clearFiles();
};
$("message").oninput = update;
document.onkeydown = (e) => {
  if (panel && e.key === "Escape" && !e.isComposing && !document.querySelector("dialog[open]")) {
    e.preventDefault();
    if (choosing) { choosing = false; pick(); }
    else panel.postMessage("hide");
    return;
  }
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
    scrollEnd();
  } finally {
    busy = false;
    update();
    $("message").focus();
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
let choosing = false,
  following = true,
  copying = false;
const selected = new Set();
const received = () =>
  (info.items || []).filter((row) => !row.sent && row.status === "ready").reverse();
function scrollEnd() {
  following = true;
  $("list").scrollTop = $("list").scrollHeight;
  $("jump").hidden = true;
}
$("list").onscroll = () => {
  const n = $("list");
  following = n.scrollHeight - n.scrollTop - n.clientHeight < 40;
  if (following) $("jump").hidden = true;
};
$("jump").onclick = scrollEnd;
$("zoomClose").onclick = () => $("zoom").close();
$("zoom").onclose = () => $("large").removeAttribute("src");
function pick() {
  const all = received(),
    current = new Set(all.map((r) => r.id));
  for (const id of selected) if (!current.has(id)) selected.delete(id);
  if (!all.length) choosing = false;
  if (!choosing) selected.clear();
  $("select").disabled = !all.length;
  $("select").textContent = choosing ? "取消多选" : "多选";
  $("selection").hidden = !choosing;
  $("all").textContent = selected.size === all.length ? "全不选" : "全选";
  $("selectedCount").textContent = "已选 " + selected.size + " 项";
  const text = all.filter((r) => selected.has(r.id)).every((r) => r.kind === "text");
  $("copyBatch").textContent = !selected.size ? "复制所选" : text ? "合并复制文字" : "复制为文件";
  $("copyBatch").disabled = copying || !selected.size;
  $("list").classList.toggle("choosing", choosing);
  for (const { el } of seen.values()) {
    const n = el.querySelector("input");
    if (n) {
      n.checked = selected.has(n.value);
      el.classList.toggle("chosen", n.checked);
    }
  }
}
$("select").onclick = () => {
  choosing = !choosing;
  pick();
};
$("all").onclick = () => {
  const all = received();
  if (selected.size === all.length) selected.clear();
  else for (const row of all) selected.add(row.id);
  pick();
};
async function copyReceived(rows) {
  if (copying || !rows.length) return;
  copying = true;
  pick();
  try {
    const text = rows.every((r) => r.kind === "text");
    if (!info.clipSupported && text) {
      const parts = await Promise.all(
        rows.map(async (row) => (await call("data/" + row.id)).text()),
      );
      await copy(parts.join("\n"));
    } else {
      await call(
        "copy",
        JSON.stringify({ ids: rows.map((r) => r.id), mode: text ? "text" : "files" }),
      );
      toast(
        text
          ? "文字已复制，可以粘贴了"
          : "已复制 " +
              rows.length +
              " 个文件，去" +
              (info.os === "darwin" ? "访达" : "资源管理器") +
              "粘贴",
      );
    }
    choosing = false;
  } finally {
    copying = false;
    pick();
  }
}
$("copyBatch").onclick = ui(() => copyReceived(received().filter((r) => selected.has(r.id))));
function record(row) {
  const e = make("article", "entry" + (row.sent ? " sent" : "")),
    head = make("div", "meta");
  const ts = new Date(row.stamp).toLocaleTimeString("zh-CN", {
    hour: "2-digit",
    minute: "2-digit",
    hour12: false,
  });
  const complete = row.status === "ready";
  const incoming = !row.sent && complete;
  const status =
    row.status === "moving"
      ? Math.floor((row.done * 100) / Math.max(1, row.size)) + "%"
      : !complete
        ? "未完成"
        : row.sent
          ? "已送达"
          : "已接收";
  if (incoming) {
    const toggle = make("input");
    toggle.type = "checkbox";
    toggle.value = row.id;
    toggle.setAttribute("aria-label", "选择" + row.name);
    toggle.onchange = () => {
      if (toggle.checked) selected.add(row.id);
      else selected.delete(row.id);
      pick();
    };
    head.append(toggle);
    e.onclick = (ev) => {
      if (choosing && !ev.target.closest("input,button,a")) toggle.click();
    };
  }
  head.append(make("b", "direction", row.sent ? "本机" : "对方"), make("time", "", ts));
  if (row.kind !== "text") head.append(make("span", "", size(row.size)));
  head.append(make("span", "outcome", status));
  e.append(head);
  const actions = make("div", "actions");
  const preview = complete && (!row.sent || row.preview);
  if (row.kind !== "text" || !preview)
    e.append(make("strong", "", row.kind === "text" ? "文字消息" : row.name));
  if (row.status === "moving") {
    const bar = make("progress");
    bar.max = Math.max(row.size, 1);
    bar.value = row.done;
    e.append(bar);
  }
  if (preview && row.kind === "text") {
    const msg = make("p", "", "正在读取…");
    e.append(msg);
    call("data/" + row.id)
      .then((r) => r.text())
      .then((s) => {
        if (!e.isConnected) return;
        msg.textContent = s.length > 3500 ? s.slice(0, 3500) + "…（复制可获取全文）" : s;
        action(actions, "复制文字", () => (row.sent ? copy(s) : copyReceived([row])));
        if (following) scrollEnd();
      })
      .catch(() => (msg.textContent = "暂时无法显示文字"));
  }
  if (
    preview &&
    row.kind === "image" &&
    row.size <= 16 * 1024 * 1024 &&
    /^(png|jpeg|gif|webp)$/.test(imageType(row))
  ) {
    const zoom = make("button", "imageFrame");
    const img = make("img", "preview");
    img.alt = "放大查看 " + row.name;
    zoom.append(img);
    e.append(zoom);
    img.onload = () => {
      if (following) scrollEnd();
    };
    img.onerror = () => zoom.remove();
    call("data/" + row.id)
      .then((r) => r.arrayBuffer())
      .then((data) => {
        if (!e.isConnected) return;
        const url = URL.createObjectURL(new Blob([data], { type: "image/" + imageType(row) }));
        toFree.set(row.id, url);
        img.src = url;
      })
      .catch(() => zoom.remove());
    zoom.onclick = () => {
      if (!img.src) return;
      $("imageName").textContent = row.name;
      $("large").src = img.src;
      $("zoom").showModal();
    };
    if (navigator.clipboard?.write && window.ClipboardItem)
      action(actions, "复制图片", async () => {
        try {
          await navigator.clipboard.write([new ClipboardItem({ "image/png": picture(row) })]);
          toast("已复制图片，可以直接粘贴");
        } catch {
          toast("这张图片无法直接复制，请尝试复制文件或保存");
        }
      });
  }
  if (incoming) {
    if (row.kind !== "text" && info.clipSupported)
      action(actions, "复制文件", () => copyReceived([row]));
    const dl = make("a", "", "保存");
    dl.href = "/download/" + row.id;
    dl.download = row.name;
    actions.append(dl);
  }
  e.append(actions);
  return e;
}
function render(rows) {
  const ids = new Set(rows.map((r) => r.id));
  for (const [key, v] of seen)
    if (!ids.has(key)) {
      v.el.remove();
      seen.delete(key);
      if (toFree.has(key)) URL.revokeObjectURL(toFree.get(key));
      toFree.delete(key);
    }
  $("clear").disabled = !rows.some((r) => r.status !== "moving");
  if (!rows.length) {
    if (!$("list").querySelector(".blank")) {
      $("list").innerHTML =
        '<div class="blank"><svg viewBox="0 0 112 64" aria-hidden="true"><rect x="3" y="5" width="58" height="42" rx="8"/><path d="M22 56h20M32 47v9"/><rect x="57" y="17" width="51" height="39" rx="7"/><path d="M52 60h60"/><path class="flow" d="M34 26h44l-7-6m7 18H34l7 6"/></svg><h3>在这里粘贴，去另一台电脑复制</h3><p>可以连续粘贴文字和截图，也可以一次拖入多张图片。</p></div>';
    }
    scrollEnd();
    choosing = false;
    selected.clear();
    $("select").disabled = true;
    $("select").textContent = "多选";
    $("selection").hidden = true;
    return;
  }
  $("list").querySelector(".blank")?.remove();
  let changed = false;
  for (const row of rows.slice().reverse()) {
    const prev = seen.get(row.id),
      key = row.done + row.status + String(row.preview);
    if (prev?.key === key) continue;
    changed = true;
    if (toFree.has(row.id)) URL.revokeObjectURL(toFree.get(row.id));
    toFree.delete(row.id);
    const el = record(row);
    if (prev) prev.el.replaceWith(el);
    else $("list").append(el);
    seen.set(row.id, { el, key });
  }
  if (changed) {
    pick();
    if (following) scrollEnd();
    else $("jump").hidden = false;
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
  $("aiSetup").textContent = p.agent || p.share ? "AI · " + $("aiState").textContent : "AI 助手";
  $("aiSetup").title = $("aiEvent").textContent || $("aiHint").textContent;
}
function syncUI(v, first) {
  const p = v.prefs;
  const on = p.sync && v.peerSync && ready();
  const hot = "F8";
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
  $("syncToggle").textContent = on ? "同步中 · 暂停" : p.sync ? "等待同步 · 暂停" : "开启同步";
  $("syncToggle").title = $("clipHint").textContent;
  $("syncToggle").className = "quiet";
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
  $("drop").title =
    ready() && !p.reviewDrop ? "点击添加文件，拖到此按钮立即发出" : "点击添加文件，支持多选";
  $("foot").textContent = first
    ? "两端加密 · 手动收发无需 AI"
    : (v.hotkey ? hot + " 呼出 · " : "") + "两端加密 · 退出前请保存收件";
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

  $("shortcut").textContent = mac ? "⌘ + Enter 发送" : "Ctrl + Enter 发送";

  $("status").textContent = {
    unpaired: "尚未配对",
    dialing: "连接中",
    retry: "正在重连",
    waiting: "等待对方",
    online: v.direct ? "已直连" : "中继已连接",
  }[v.state];
  $("status").className = ready() ? "good" : "";
  const entering = $("desk").hidden && !first;
  $("pair").hidden = !first;
  $("desk").hidden = first;
  document.body.classList.toggle("chat", !first);
  if (entering && !document.querySelector("dialog[open]")) $("message").focus();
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
  $("aiPanel").close();
  $("zoom").close();
  $("pair").hidden = $("desk").hidden = $("tools").hidden = $("note").hidden = true;
  document.body.classList.remove("chat");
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
setInterval(poll, 550);
document.addEventListener("visibilitychange", () => {
  if (!document.hidden) poll();
});
