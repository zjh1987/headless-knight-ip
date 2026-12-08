const state = {
  hosts: [],
  selectedId: null,
  group: "",
  query: "",
  pollTimer: null,
  eventSource: null,
  loading: false,
};

const $ = (selector) => document.querySelector(selector);

async function api(path, options = {}, authRedirect = true) {
  const res = await fetch(path, {
    headers: { "Content-Type": "application/json" },
    ...options,
  });
  if (res.status === 401 && authRedirect) {
    showLogin();
    throw new Error("未登录");
  }
  if (!res.ok) {
    let message = res.statusText;
    try {
      const data = await res.json();
      if (data && data.error) message = data.error;
    } catch (_) {}
    throw new Error(message);
  }
  if (res.status === 204) return null;
  return res.json();
}

function showLogin() {
  stopUpdates();
  $("#list-view").hidden = true;
  $("#login-view").hidden = false;
  $("#detail").hidden = true;
}

function showList() {
  $("#login-view").hidden = true;
  $("#list-view").hidden = false;
}

function toast(message) {
  const el = $("#toast");
  el.textContent = message;
  el.hidden = false;
  clearTimeout(toast.timer);
  toast.timer = setTimeout(() => { el.hidden = true; }, 1800);
}

function relativeTime(iso) {
  const diff = Math.max(0, (Date.now() - new Date(iso).getTime()) / 1000);
  if (diff < 60) return `${Math.floor(diff)} 秒前`;
  if (diff < 3600) return `${Math.floor(diff / 60)} 分钟前`;
  if (diff < 86400) return `${Math.floor(diff / 3600)} 小时前`;
  return `${Math.floor(diff / 86400)} 天前`;
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch (_) {
    const area = document.createElement("textarea");
    area.value = text;
    document.body.appendChild(area);
    area.select();
    document.execCommand("copy");
    area.remove();
  }
  toast(`已复制 ${text}`);
}

function el(tag, className, text) {
  const node = document.createElement(tag);
  if (className) node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

async function refresh() {
  if (state.loading) return;
  state.loading = true;
  try {
    const hosts = await api("/api/v1/hosts");
    state.hosts = Array.isArray(hosts) ? hosts : [];
    render();
    if (state.selectedId !== null) {
      const current = state.hosts.find((h) => h.id === state.selectedId);
      if (current) fillDetail(current, false);
    }
  } catch (err) {
    if (err.message === "未登录") {
      throw err;
    }
    console.error(err);
  } finally {
    state.loading = false;
  }
}

function render() {
  const onlineCount = state.hosts.filter((h) => h.online).length;
  $("#summary").textContent = state.hosts.length
    ? `${onlineCount}/${state.hosts.length} 在线`
    : "";

  renderGroups();

  const container = $("#hosts");
  container.replaceChildren();
  const filtered = state.hosts.filter((host) => {
    if (state.group && host.group_name !== state.group) return false;
    if (!state.query) return true;
    const haystack = [host.display_name, host.hostname, host.note, host.group_name, host.primary_ip, (host.tags || []).join(" ")]
      .join(" ")
      .toLowerCase();
    return haystack.includes(state.query.toLowerCase());
  });

  $("#empty").hidden = state.hosts.length !== 0;
  for (const host of filtered) {
    container.appendChild(renderCard(host));
  }
}

function renderGroups() {
  const groups = Array.from(new Set(state.hosts.map((h) => h.group_name).filter(Boolean)));
  const wrap = $("#groups");
  wrap.replaceChildren();
  if (groups.length === 0) return;

  const makeChip = (label, value) => {
    const chip = el("button", "chip", label);
    chip.type = "button";
    if (state.group === value) chip.classList.add("active");
    chip.addEventListener("click", () => {
      state.group = state.group === value ? "" : value;
      render();
    });
    return chip;
  };
  wrap.appendChild(makeChip("全部", ""));
  for (const group of groups) wrap.appendChild(makeChip(group, group));
}

function renderCard(host) {
  const card = el("article", "host-card");
  const header = el("header");
  const dot = el("span", `dot${host.online ? " online" : ""}`);
  const title = el("h2", "", host.display_name || host.hostname);
  header.append(dot, title);
  if (host.group_name) header.appendChild(el("span", "chip", host.group_name));
  card.appendChild(header);

  if (host.primary_ip) {
    const ip = el("button", "ip-button", host.primary_ip);
    ip.type = "button";
    ip.addEventListener("click", (event) => {
      event.stopPropagation();
      copyText(host.primary_ip);
    });
    card.appendChild(ip);
  } else {
    card.appendChild(el("span", "ip-placeholder", "暂无 IP"));
  }

  const meta = el("div", "meta");
  meta.appendChild(el("span", "", host.online ? "在线" : `最后在线 ${relativeTime(host.last_seen)}`));
  if (host.note) meta.appendChild(el("span", "", host.note));
  for (const tag of host.tags || []) meta.appendChild(el("span", "tag", tag));
  card.appendChild(meta);

  card.addEventListener("click", () => openDetail(host.id));
  return card;
}

function openDetail(id) {
  state.selectedId = id;
  const host = state.hosts.find((h) => h.id === id);
  if (!host) return;
  fillDetail(host, true);
  $("#detail").hidden = false;
}

function fillDetail(host, syncForm = false) {
  $("#detail-title").textContent = host.display_name || host.hostname;
  const metaParts = [
    host.online ? "在线" : `离线 · 最后在线 ${relativeTime(host.last_seen)}`,
    host.hostname,
    `${host.os}/${host.arch}`,
    host.group_name,
  ].filter(Boolean);
  $("#detail-meta").textContent = metaParts.join(" · ");

  const tbody = $("#iface-body");
  tbody.replaceChildren();
  for (const ifc of host.interfaces || []) {
    const tr = el("tr");
    tr.appendChild(el("td", "", ifc.name));
    const addr = [...(ifc.ipv4 || []), ...(ifc.ipv6 || [])].join("\n");
    const ipCell = el("td", "", addr || "-");
    if (ifc.ipv4 && ifc.ipv4.length > 0) {
      ipCell.style.cursor = "copy";
      ipCell.title = "点击复制";
      ipCell.addEventListener("click", () => copyText(ifc.ipv4[0]));
    }
    tr.appendChild(ipCell);
    tr.appendChild(el("td", "", ifc.mac || "-"));
    tbody.appendChild(tr);
  }

  if (syncForm) {
    const form = $("#edit-form");
    form.display_name.value = host.display_name || "";
    form.note.value = host.note || "";
    form.group_name.value = host.group_name || "";
    form.tags.value = (host.tags || []).join(", ");
  }

  const wolBtn = $("#wol-btn");
  const hint = $("#wol-hint");
  wolBtn.disabled = !host.wol_supported || !(host.interfaces || []).some((i) => i.mac);
  hint.hidden = false;
  hint.textContent = wolBtn.disabled
    ? "该主机与服务端不在同一广播域（或缺少 MAC），无法远程唤醒。"
    : "唤醒仅在服务端与主机处于同一广播域时有效。";
}

async function saveDetail(event) {
  event.preventDefault();
  if (state.selectedId === null) return;
  const form = $("#edit-form");
  const payload = {
    display_name: form.display_name.value.trim(),
    note: form.note.value.trim(),
    group_name: form.group_name.value.trim(),
    tags: form.tags.value.split(",").map((t) => t.trim()).filter(Boolean),
  };
  try {
    await api(`/api/v1/hosts/${state.selectedId}`, {
      method: "PATCH",
      body: JSON.stringify(payload),
    });
    toast("已保存");
    await refresh();
  } catch (err) {
    toast(`保存失败：${err.message}`);
  }
}

async function wakeHost() {
  if (state.selectedId === null) return;
  try {
    await api(`/api/v1/hosts/${state.selectedId}/wol`, { method: "POST", body: "{}" });
    toast("已发送唤醒魔术包");
  } catch (err) {
    toast(`唤醒失败：${err.message}`);
  }
}

async function deleteHost() {
  if (state.selectedId === null) return;
  if (!confirm("确定删除这条主机记录？agent 下次上报后它会重新出现。")) return;
  try {
    await api(`/api/v1/hosts/${state.selectedId}`, { method: "DELETE" });
    state.selectedId = null;
    $("#detail").hidden = true;
    toast("已删除");
    await refresh();
  } catch (err) {
    toast(`删除失败：${err.message}`);
  }
}

function startUpdates() {
  stopUpdates();
  refresh().catch(() => {});
  state.pollTimer = setInterval(() => {
    refresh().catch(() => {});
  }, 10000);
  try {
    state.eventSource = new EventSource("/api/v1/events");
    state.eventSource.addEventListener("hosts", () => scheduleRefresh());
  } catch (_) {
    state.eventSource = null;
  }
}

// 多台主机同时上报时合并刷新，避免列表高频重绘。
let refreshTimer = null;
function scheduleRefresh() {
  if (refreshTimer) return;
  refreshTimer = setTimeout(() => {
    refreshTimer = null;
    refresh().catch(() => {});
  }, 800);
}

function stopUpdates() {
  if (state.pollTimer) clearInterval(state.pollTimer);
  state.pollTimer = null;
  if (state.eventSource) state.eventSource.close();
  state.eventSource = null;
}

$("#login-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const errorEl = $("#login-error");
  errorEl.hidden = true;
  try {
    await api("/api/v1/auth/login", {
      method: "POST",
      body: JSON.stringify({ password: $("#password").value }),
    }, false);
    $("#password").value = "";
    showList();
    startUpdates();
  } catch (err) {
    errorEl.textContent = err.message === "invalid password" ? "密码错误" : err.message;
    errorEl.hidden = false;
  }
});

$("#search").addEventListener("input", (event) => {
  state.query = event.target.value.trim();
  render();
});

$("#detail-close").addEventListener("click", () => {
  $("#detail").hidden = true;
  state.selectedId = null;
});

$("#detail").addEventListener("click", (event) => {
  if (event.target === $("#detail")) {
    $("#detail").hidden = true;
    state.selectedId = null;
  }
});

$("#edit-form").addEventListener("submit", saveDetail);
$("#wol-btn").addEventListener("click", wakeHost);
$("#delete-btn").addEventListener("click", deleteHost);

refresh().then(() => {
  showList();
  startUpdates();
}).catch(() => {
  showLogin();
});

$("#admin-btn").addEventListener("click", () => {
  $("#admin").hidden = false;
});

$("#admin-close").addEventListener("click", () => {
  $("#admin").hidden = true;
});

$("#admin").addEventListener("click", (event) => {
  if (event.target === $("#admin")) {
    $("#admin").hidden = true;
  }
});

$("#password-form").addEventListener("submit", async (event) => {
  event.preventDefault();
  const form = $("#password-form");
  if (form.new_password.value !== form.confirm_password.value) {
    toast("两次输入的新密码不一致");
    return;
  }
  try {
    await api(
      "/api/v1/auth/password",
      {
        method: "POST",
        body: JSON.stringify({
          current_password: form.current_password.value,
          new_password: form.new_password.value,
        }),
      },
      false
    );
    form.reset();
    $("#admin").hidden = true;
    toast("密码已更新");
  } catch (err) {
    toast(err.message === "current password is incorrect" ? "当前密码错误" : `修改失败：${err.message}`);
  }
});

$("#logout-btn").addEventListener("click", async () => {
  try {
    await api("/api/v1/auth/logout", { method: "POST" });
  } catch (_) {}
  $("#admin").hidden = true;
  showLogin();
});

let installInfo = null;

async function openInstall() {
  try {
    if (!installInfo) {
      installInfo = await api("/api/v1/agent/install");
    }
    const token = installInfo.agent_token || "";
    const origin = window.location.origin;
    const servers = (installInfo.server_urls || []).filter(Boolean);
    const serverArg = servers.length ? servers.join(",") : origin;
    $("#cmd-win").textContent =
      `& ([scriptblock]::Create((irm -UseBasicParsing ${origin}/downloads/install.ps1))) -Server "${serverArg}" -Token "${token}"`;
    $("#cmd-linux").textContent =
      `curl -fsSL ${origin}/downloads/install.sh | sudo sh -s -- "${serverArg}" ${token}`;
    $("#cmd-linux-root").textContent =
      `curl -fsSL ${origin}/downloads/install.sh | sh -s -- "${serverArg}" ${token}`;
    $("#agent-token").textContent = token;
    $("#maint-win").textContent =
      'Get-Content "$env:ProgramData\\headless-ip\\agent.log" -Tail 20\nUnregister-ScheduledTask -TaskName HeadlessKnightIPAgent -Confirm:$false';
    $("#maint-linux").textContent =
      "journalctl -u headless-ip-agent -f\nsystemctl disable --now headless-ip-agent\nrm -f /etc/systemd/system/headless-ip-agent.service /usr/local/bin/headless-ip-agent";
    $("#install").hidden = false;
  } catch (err) {
    toast(`获取安装信息失败：${err.message}`);
  }
}

$("#add-host-btn").addEventListener("click", openInstall);

$("#install-close").addEventListener("click", () => {
  $("#install").hidden = true;
});

$("#install").addEventListener("click", (event) => {
  if (event.target === $("#install")) {
    $("#install").hidden = true;
    return;
  }
  const btn = event.target.closest("[data-copy]");
  if (!btn) return;
  const targets = {
    win: "#cmd-win",
    linux: "#cmd-linux",
    "linux-root": "#cmd-linux-root",
    token: "#agent-token",
    "maint-win": "#maint-win",
    "maint-linux": "#maint-linux",
  };
  const el = $(targets[btn.dataset.copy]);
  if (el) copyText(el.textContent);
});
