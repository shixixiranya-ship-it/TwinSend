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
  if (!r.ok) throw new Error((await r.text()).trim() || "操作失败");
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
    document.body.classList.add("drag");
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
  add(e.dataTransfer.files);
};
document.onpaste = (e) => {
  if ($("desk").hidden || busy || $("settings").open || !e.clipboardData) return;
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
    !$("settings").open &&
    !$("desk").hidden
  ) {
    e.preventDefault();
    $("send").click();
  }
};
$("send").onclick = ui(async () => {
  if (busy || !ready()) return;
  const str = $("message").value,
    blob = new Blob([str], { type: "text/plain" });
  if (blob.size > 4194304) throw new Error("文字超过 4 MiB，请保存成文件发送");
  busy = true;
  update();
  const send = (data, name, kind) =>
    call("send", data, { "X-Name": encodeURIComponent(name), "X-Kind": kind });
  try {
    if (str) {
      await send(blob, "文字-" + stamp() + ".txt", "text");
      $("message").value = "";
    }
    while (files.length) {
      const f = files[0];
      await send(f, f.name, imageKind(f) ? "image" : "file");
      files.shift();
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
});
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
    online: "已连接",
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
