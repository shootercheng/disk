(() => {
  const state = {
    meta: null,
    items: [],
    itemMap: new Map(),
    selected: new Set(),
    lastPreview: null,
    currentExplainPath: null,
    ws: null,
    wsRetryTimer: null,
    scanStatus: "idle",
    scanLogLines: [],
  };

  const MAX_LOG_LINES = 500;
  const el = (id) => document.getElementById(id);

  function escapeHtml(str) {
    return String(str ?? "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function formatSize(bytes) {
    const b = Math.max(0, Number(bytes) || 0);
    const units = ["TB", "GB", "MB", "KB"];
    const caps = [1024 ** 4, 1024 ** 3, 1024 ** 2, 1024];
    for (let i = 0; i < units.length; i++) {
      if (b >= caps[i]) {
        const val = (b / caps[i]).toFixed(2).replace(/\.?0+$/, "");
        return `${val}${units[i]}`;
      }
    }
    return `${Math.round(b)}B`;
  }

  let toastTimer = null;
  function showToast(msg) {
    const t = el("toast");
    t.textContent = msg;
    t.classList.remove("hidden");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => t.classList.add("hidden"), 2800);
  }

  async function apiGet(url) {
    const res = await fetch(url, { credentials: "same-origin" });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  }

  async function apiPost(url, body) {
    const headers = { "Content-Type": "application/json" };
    if (state.meta?.csrfToken) {
      headers["X-Disk-Web-Token"] = state.meta.csrfToken;
    }
    const res = await fetch(url, {
      method: "POST",
      credentials: "same-origin",
      headers,
      body: JSON.stringify(body),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) throw new Error(data.error || `HTTP ${res.status}`);
    return data;
  }

  function appendScanLog(line) {
    if (!line) return;
    state.scanLogLines.push(line);
    if (state.scanLogLines.length > MAX_LOG_LINES) {
      state.scanLogLines.splice(0, state.scanLogLines.length - MAX_LOG_LINES);
    }
    const box = el("scanConsole");
    box.textContent = state.scanLogLines.join("\n");
    if (el("scanAutoScroll").checked) {
      box.scrollTop = box.scrollHeight;
    }
  }

  function clearScanLog() {
    state.scanLogLines = [];
    el("scanConsole").textContent = "等待扫描任务...";
  }

  function updateScanStatusUI(status, info = {}) {
    state.scanStatus = status || "idle";
    const badge = el("scanStatusBadge");
    const summary = el("scanSummaryText");
    const startBtn = el("btnStartScan");
    const cancelBtn = el("btnCancelScan");

    const map = {
      idle: ["空闲", "pill"],
      running: ["扫描中", "pill running"],
      completed: ["已完成", "pill ok"],
      cancelled: ["已取消", "pill warn"],
      failed: ["失败", "pill warn"],
    };
    const [label, cls] = map[state.scanStatus] || [state.scanStatus, "pill"];
    badge.textContent = label;
    badge.className = cls;

    const isRunning = state.scanStatus === "running";
    startBtn.disabled = isRunning;
    cancelBtn.classList.toggle("hidden", !isRunning);

    const parts = [];
    if (typeof info.matchedCount === "number" && info.matchedCount > 0) {
      parts.push(`命中 ${info.matchedCount} 项`);
    }
    if (typeof info.durationMs === "number" && info.durationMs > 0) {
      parts.push(`耗时 ${(info.durationMs / 1000).toFixed(2)}s`);
    }
    if (info.error) {
      parts.push(`错误：${info.error}`);
    }
    summary.textContent = parts.join(" · ");
  }

  function connectScanWS() {
    if (state.ws && (state.ws.readyState === WebSocket.OPEN || state.ws.readyState === WebSocket.CONNECTING)) {
      return;
    }
    const proto = location.protocol === "https:" ? "wss:" : "ws:";
    const wsUrl = `${proto}//${location.host}/api/ws/scan`;
    const wsBadge = el("wsBadge");
    wsBadge.textContent = "WebSocket：连接中";
    wsBadge.className = "pill";

    const socket = new WebSocket(wsUrl);
    state.ws = socket;

    socket.onopen = () => {
      wsBadge.textContent = "WebSocket：已连接";
      wsBadge.className = "pill ok";
    };

    socket.onmessage = (ev) => {
      let msg = null;
      try {
        msg = JSON.parse(ev.data);
      } catch {
        return;
      }
      switch (msg.type) {
        case "status":
          updateScanStatusUI(msg.status, msg);
          break;
        case "started":
          state.scanLogLines = [];
          appendScanLog(msg.message || `开始扫描：${msg.rootPath}`);
          updateScanStatusUI("running", { matchedCount: 0 });
          el("scanPanelBody").classList.remove("hidden");
          el("btnToggleScanPanel").textContent = "收起";
          break;
        case "entry":
          appendScanLog(msg.line || `[${msg.itemType}]:${msg.path},${msg.sizeHuman}`);
          updateScanStatusUI("running", { matchedCount: msg.matchedCount });
          break;
        case "log":
          appendScanLog(`[${(msg.level || "info").toUpperCase()}] ${msg.message}`);
          break;
        case "done": {
          updateScanStatusUI(msg.status, msg);
          const doneMsg = msg.status === "completed"
            ? `扫描完成：命中 ${msg.matchedCount || 0} 项，耗时 ${((msg.durationMs || 0) / 1000).toFixed(2)}s，已加载 ${msg.scanPath || ""}`
            : msg.status === "cancelled"
              ? `扫描已取消：已保留 ${msg.matchedCount || 0} 项部分结果`
              : `扫描失败：${msg.error || "未知错误"}`;
          appendScanLog(doneMsg);
          showToast(doneMsg);
          // Refresh metadata and item table automatically after scan finishes.
          apiGet("/api/meta")
            .then((m) => {
              state.meta = m;
              renderMeta();
              return loadItems();
            })
            .catch((e) => showToast(`刷新列表失败：${e.message}`));
          break;
        }
        default:
          break;
      }
    };

    socket.onerror = () => {
      wsBadge.textContent = "WebSocket：异常";
      wsBadge.className = "pill warn";
    };

    socket.onclose = () => {
      wsBadge.textContent = "WebSocket：已断开";
      wsBadge.className = "pill warn";
      clearTimeout(state.wsRetryTimer);
      state.wsRetryTimer = setTimeout(connectScanWS, 3000);
    };
  }

  function calcThresholdBytes() {
    const val = Math.max(1, Number(el("scanThresholdVal").value) || 100);
    const unit = el("scanThresholdUnit").value;
    const factors = { KB: 1024, MB: 1024 ** 2, GB: 1024 ** 3 };
    return Math.round(val * (factors[unit] || 1024 ** 2));
  }

  async function handleStartScan(ev) {
    ev.preventDefault();
    const rootPath = el("scanRootPath").value.trim();
    if (!rootPath) {
      showToast("请输入要扫描的目录路径");
      el("scanRootPath").focus();
      return;
    }
    const payload = {
      rootPath,
      thresholdBytes: calcThresholdBytes(),
      parallelism: Math.max(1, parseInt(el("scanParallelism").value, 10) || 1),
      usageType: el("scanUsageType").value,
      outputPath: el("scanOutputPath").value.trim(),
    };
    try {
      updateScanStatusUI("running", { matchedCount: 0 });
      await apiPost("/api/scan/start", payload);
    } catch (err) {
      updateScanStatusUI("failed", { error: err.message });
      showToast(`启动扫描失败：${err.message}`);
    }
  }

  async function handleCancelScan() {
    try {
      await apiPost("/api/scan/cancel", {});
      showToast("已发送取消请求...");
    } catch (err) {
      showToast(`取消失败：${err.message}`);
    }
  }

  function renderMeta() {
    const m = state.meta;
    if (!m) return;
    if (m.scanLoaded) {
      el("metaInfo").textContent = `扫描文件：${m.scanPath}${m.adviceLoaded ? ` · 建议文件：${m.advicePath}` : ""}`;
      el("scanRequiredBanner").classList.add("hidden");
    } else {
      el("metaInfo").textContent = `扫描文件：${m.scanPath}（尚未生成，请先执行扫描）`;
      el("scanRequiredBanner").classList.remove("hidden");
    }
    if (!el("scanOutputPath").value && m.scanPath) {
      el("scanOutputPath").value = m.scanPath;
    }
    const ab = el("adviceBadge");
    if (m.adviceLoaded) {
      ab.textContent = "AI 建议：已加载";
      ab.className = "pill ok";
    } else {
      ab.textContent = "AI 建议：未加载";
      ab.className = "pill warn";
    }
    const lb = el("llmBadge");
    if (m.llmEnabled) {
      lb.textContent = `LLM 说明：${m.llmModel}`;
      lb.className = "pill ok";
    } else {
      lb.textContent = "LLM 说明：未配置";
      lb.className = "pill warn";
    }
  }

  function renderStats(stats) {
    if (stats) {
      el("statTotal").textContent = stats.total;
      el("statPending").textContent = stats.pending;
      el("statDeleted").textContent = stats.deleted;
      el("statDeleteAdvice").textContent = stats.deleteAdvice;
    }
    updateSelectionStats();
  }

  function updateSelectionStats() {
    let count = 0;
    let fileBytes = 0;
    for (const p of state.selected) {
      const it = state.itemMap.get(p);
      if (!it || it.deleted || it.protected) continue;
      count++;
      if (it.type === "File") {
        fileBytes += it.sizeBytes || 0;
      }
    }
    el("statSelected").textContent = `${count} 项 · ${formatSize(fileBytes)}`;
    const btn = el("btnPreviewDelete");
    btn.textContent = `预览待删除 (${count})`;
    btn.disabled = count === 0;
  }

  function actionBadge(item) {
    if (item.protected) return `<span class="badge badge-protected">保护/保留</span>`;
    if (!item.action) return `<span class="badge badge-none">未评估</span>`;
    const map = { delete: "建议删除", review: "需复核", keep: "建议保留" };
    return `<span class="badge badge-${escapeHtml(item.action)}">${escapeHtml(map[item.action] || item.action)}</span>`;
  }

  function riskBadge(risk) {
    if (!risk) return `<span class="badge badge-none">-</span>`;
    const map = { low: "低", medium: "中", high: "高" };
    return `<span class="badge badge-${escapeHtml(risk)}">${escapeHtml(map[risk] || risk)}</span>`;
  }

  function renderItems() {
    const tbody = el("itemsBody");
    if (state.meta && !state.meta.scanLoaded) {
      tbody.innerHTML = `<tr><td colspan="8" class="empty-cell">尚未加载扫描结果，请在上方「实时磁盘扫描」输入目录路径并点击「开始扫描」。</td></tr>`;
      el("checkAllVisible").checked = false;
      return;
    }
    if (state.items.length === 0) {
      tbody.innerHTML = `<tr><td colspan="8" class="empty-cell">没有符合筛选条件的记录</td></tr>`;
      el("checkAllVisible").checked = false;
      return;
    }

    tbody.innerHTML = state.items.map((it) => {
      const disabled = it.deleted || it.protected;
      const checked = state.selected.has(it.path) && !disabled;
      const rowCls = [
        it.deleted ? "row-deleted" : "",
        it.protected ? "row-protected" : "",
      ].filter(Boolean).join(" ");
      const typeLabel = it.type === "Folder"
        ? `<span class="badge badge-folder">文件夹</span>`
        : `<span class="badge badge-file">文件</span>`;
      const statusTag = it.deleted ? ` <span class="badge badge-deleted">已删除</span>` : "";
      const folderBtn = it.type === "Folder" && !it.deleted
        ? `<button class="btn btn-ghost btn-sm btn-view-folder" data-path="${escapeHtml(it.path)}">查看内容</button>`
        : "";
      const explainBtn = `<button class="btn btn-ghost btn-sm btn-explain" data-path="${escapeHtml(it.path)}">AI 说明</button>`;
      return `
        <tr class="${rowCls}">
          <td class="col-check">
            <input type="checkbox" class="row-check" data-path="${escapeHtml(it.path)}" ${checked ? "checked" : ""} ${disabled ? "disabled" : ""} />
          </td>
          <td class="col-type">${typeLabel}</td>
          <td>
            <div class="item-name">${escapeHtml(it.name)}${statusTag}</div>
            <div class="item-path mono">${escapeHtml(it.path)}</div>
          </td>
          <td class="col-size mono">${escapeHtml(it.sizeText)}</td>
          <td class="col-advice">${actionBadge(it)}</td>
          <td class="col-risk">${riskBadge(it.risk)}</td>
          <td class="col-reason small muted">${escapeHtml(it.reason || "-")}</td>
          <td class="col-ops"><div class="ops-group">${explainBtn}${folderBtn}</div></td>
        </tr>
      `;
    }).join("");

    syncCheckAllVisible();
  }

  function syncCheckAllVisible() {
    const selectable = state.items.filter((it) => !it.deleted && !it.protected);
    const allChecked = selectable.length > 0 && selectable.every((it) => state.selected.has(it.path));
    el("checkAllVisible").checked = allChecked;
  }

  async function loadItems() {
    const [sort, order] = el("sortSelect").value.split(":");
    const params = new URLSearchParams({
      type: el("typeFilter").value,
      status: el("statusFilter").value,
      action: el("actionFilter").value,
      risk: el("riskFilter").value,
      q: el("searchInput").value.trim(),
      sort,
      order,
    });
    const data = await apiGet(`/api/items?${params.toString()}`);
    if (state.meta && typeof data.scanLoaded === "boolean") {
      state.meta.scanLoaded = data.scanLoaded;
    }
    state.items = data.items || [];
    state.itemMap.clear();
    for (const it of state.items) {
      state.itemMap.set(it.path, it);
      if (it.deleted || it.protected) {
        state.selected.delete(it.path);
      }
    }
    renderItems();
    renderStats(data.stats);
  }

  async function openExplain(path, force = false) {
    state.currentExplainPath = path;
    el("explainBackdrop").classList.remove("hidden");
    el("explainDrawer").classList.remove("hidden");
    el("explainBody").innerHTML = `<p class="muted">正在分析 <span class="mono">${escapeHtml(path)}</span> ...</p>`;
    try {
      const exp = await apiPost("/api/explain", { path, force });
      const cacheTag = exp.cached ? `<span class="badge badge-none">来自内存缓存</span>` : `<span class="badge badge-delete">本次分析</span>`;
      const protBlock = exp.protected
        ? `<div class="warning-box"><strong>保护规则：</strong>${escapeHtml(exp.protectedReason)}</div>`
        : "";
      el("explainBody").innerHTML = `
        <div class="explain-card">
          ${protBlock}
          <div class="preview-item-meta">
            ${cacheTag}
            <span class="badge badge-${escapeHtml(exp.action)}">建议：${escapeHtml(exp.action)}</span>
            ${riskBadge(exp.risk)}
            ${exp.category ? `<span class="badge badge-file">${escapeHtml(exp.category)}</span>` : ""}
          </div>
          <div class="explain-section">
            <div class="explain-section-title">路径</div>
            <div class="mono small" style="word-break:break-all">${escapeHtml(exp.path)}</div>
          </div>
          <div class="explain-section">
            <div class="explain-section-title">用途说明</div>
            <div>${escapeHtml(exp.summary || "暂无说明")}</div>
          </div>
          <div class="explain-section">
            <div class="explain-section-title">删除影响</div>
            <div>${escapeHtml(exp.impact || "暂无说明")}</div>
          </div>
          <div class="small muted">模型：${escapeHtml(exp.model || "-")} · 时间：${escapeHtml(exp.createdAt || "-")}</div>
        </div>
      `;
    } catch (err) {
      el("explainBody").innerHTML = `<div class="result-error">分析失败：${escapeHtml(err.message)}</div>`;
    }
  }

  function closeExplain() {
    el("explainBackdrop").classList.add("hidden");
    el("explainDrawer").classList.add("hidden");
  }

  function renderFolderEntriesTable(contents) {
    if (!contents || !contents.entries || contents.entries.length === 0) {
      return `<p class="small muted">该文件夹为空。</p>`;
    }
    const rows = contents.entries.map((entry) => `
      <tr>
        <td>${escapeHtml(entry.type)}</td>
        <td class="mono" style="word-break:break-all">${escapeHtml(entry.name)}</td>
        <td class="col-size mono">${escapeHtml(entry.sizeText || "-")}</td>
      </tr>
    `).join("");
    const truncNote = contents.truncated
      ? `<p class="small muted" style="margin:6px 0 0">共 ${contents.totalCount} 项，仅显示前 ${contents.entries.length} 项。</p>`
      : `<p class="small muted" style="margin:6px 0 0">共 ${contents.totalCount} 项。</p>`;
    return `
      <table class="child-table">
        <thead><tr><th style="width:76px">类型</th><th>名称</th><th class="col-size">大小</th></tr></thead>
        <tbody>${rows}</tbody>
      </table>
      ${truncNote}
    `;
  }

  async function openFolderModal(path) {
    el("folderModal").classList.remove("hidden");
    el("folderModalPath").textContent = path;
    el("folderModalBody").innerHTML = `<p class="muted">正在读取文件夹内容...</p>`;
    try {
      const contents = await apiGet(`/api/folder-contents?path=${encodeURIComponent(path)}`);
      el("folderModalBody").innerHTML = renderFolderEntriesTable(contents);
    } catch (err) {
      el("folderModalBody").innerHTML = `<div class="result-error">读取失败：${escapeHtml(err.message)}</div>`;
    }
  }

  function closeFolderModal() {
    el("folderModal").classList.add("hidden");
  }

  async function openPreviewModal() {
    const paths = Array.from(state.selected);
    if (paths.length === 0) return;
    try {
      const data = await apiPost("/api/delete/preview", { paths });
      state.lastPreview = data;
      const s = data.summary;
      el("previewStats").innerHTML = `
        <div class="preview-chip">共选 <strong>${s.total}</strong> 项（文件 ${s.fileCount} / 文件夹 ${s.folderCount}）</div>
        <div class="preview-chip">可删除 <strong>${s.readyCount}</strong> 项</div>
        <div class="preview-chip">已不存在 <strong>${s.missingCount}</strong> 项</div>
        <div class="preview-chip">非空跳过 <strong>${s.nonEmptyCount}</strong> 项</div>
        <div class="preview-chip">预计释放 <strong class="text-red">${escapeHtml(s.reclaimSizeText)}</strong></div>
      `;

      const statusLabel = {
        ready: "可删除",
        missing: "已不存在（将标记 deleted）",
        non_empty: "非空文件夹（跳过）",
        protected: "保护路径（拦截）",
        symlink: "符号链接（拦截）",
        already_deleted: "已标记删除",
        error: "检查失败",
      };

      el("previewList").innerHTML = data.orderedItems.map((it) => {
        const statusCls = it.status === "ready" ? "badge-ready"
          : (it.status === "missing" ? "badge-missing"
            : (it.status === "non_empty" ? "badge-non_empty" : "badge-blocked"));
        const folderBlock = it.status === "non_empty" && it.folderContents
          ? `
            <div class="folder-contents-box">
              <div class="folder-contents-title">该文件夹包含 ${it.childrenCount} 个子项（请先删除内部文件后再删除空文件夹）：</div>
              ${renderFolderEntriesTable(it.folderContents)}
            </div>
          `
          : "";
        return `
          <div class="preview-item">
            <div class="preview-item-head">
              <div>
                <div class="item-name">${escapeHtml(it.name)}</div>
                <div class="item-path mono">${escapeHtml(it.path)}</div>
              </div>
              <div class="preview-item-meta">
                <span class="mono small">${escapeHtml(it.sizeText)}</span>
                <span class="badge ${it.type === "Folder" ? "badge-folder" : "badge-file"}">${it.type === "Folder" ? "文件夹" : "文件"}</span>
                ${it.risk ? riskBadge(it.risk) : ""}
                <span class="badge ${statusCls}">${escapeHtml(statusLabel[it.status] || it.status)}</span>
              </div>
            </div>
            <div class="small muted" style="margin-top:4px">${escapeHtml(it.statusMessage)}</div>
            ${folderBlock}
          </div>
        `;
      }).join("");

      const proceedBtn = el("btnProceedConfirm");
      proceedBtn.disabled = s.readyCount === 0 && s.missingCount === 0;
      el("previewModal").classList.remove("hidden");
    } catch (err) {
      showToast(`预览失败：${err.message}`);
    }
  }

  function openConfirmModal() {
    if (!state.lastPreview) return;
    const s = state.lastPreview.summary;
    const hasHighRisk = state.lastPreview.orderedItems.some(
      (it) => it.status === "ready" && it.highRisk
    );
    el("confirmSummaryText").innerHTML =
      `即将永久删除 <strong>${s.readyCount}</strong> 项，并标记 <strong>${s.missingCount}</strong> 项已不存在记录；预计释放 <strong class="text-red">${escapeHtml(s.reclaimSizeText)}</strong>。`;
    const skipParts = [];
    if (s.nonEmptyCount > 0) skipParts.push(`${s.nonEmptyCount} 个非空文件夹`);
    if (s.protectedCount > 0) skipParts.push(`${s.protectedCount} 个保护路径`);
    el("confirmSkipNote").textContent = skipParts.length > 0
      ? `注：以下项目将在执行时自动跳过：${skipParts.join("、")}。`
      : "";

    const wrap = el("highRiskConfirmWrap");
    const cb = el("highRiskCheckbox");
    cb.checked = false;
    if (hasHighRisk) {
      wrap.classList.remove("hidden");
      el("btnExecuteDelete").disabled = true;
    } else {
      wrap.classList.add("hidden");
      el("btnExecuteDelete").disabled = false;
    }

    el("previewModal").classList.add("hidden");
    el("confirmModal").classList.remove("hidden");
  }

  async function executeDelete() {
    if (!state.lastPreview) return;
    const paths = state.lastPreview.orderedItems.map((it) => it.path);
    const confirmHighRisk = el("highRiskCheckbox").checked;
    el("btnExecuteDelete").disabled = true;
    try {
      const data = await apiPost("/api/delete", { paths, confirmHighRisk });
      el("confirmModal").classList.add("hidden");

      const s = data.summary;
      el("resultStats").innerHTML = `
        <div class="preview-chip">删除成功 <strong class="text-green">${s.deleted}</strong> 项</div>
        <div class="preview-chip">已不存在标记 <strong>${s.markedMissing}</strong> 项</div>
        <div class="preview-chip">跳过 <strong>${s.skipped}</strong> 项</div>
        <div class="preview-chip">失败 <strong class="text-red">${s.failed}</strong> 项</div>
      `;

      const errBox = el("resultWritebackErr");
      if (data.writebackErr) {
        errBox.textContent = `警告：scan.txt 回写失败：${data.writebackErr}`;
        errBox.classList.remove("hidden");
      } else {
        errBox.classList.add("hidden");
      }

      const labelMap = {
        deleted: ["已删除", "badge-ready"],
        marked_missing: ["已标记不存在", "badge-missing"],
        skipped: ["已跳过", "badge-none"],
        failed: ["失败", "badge-blocked"],
      };
      el("resultList").innerHTML = data.results.map((r) => {
        const [lbl, cls] = labelMap[r.status] || [r.status, "badge-none"];
        return `
          <div class="result-item">
            <div class="preview-item-head">
              <div class="mono small" style="word-break:break-all">${escapeHtml(r.path)}</div>
              <span class="badge ${cls}">${lbl}</span>
            </div>
            <div class="small muted" style="margin-top:4px">${escapeHtml(r.message)}</div>
          </div>
        `;
      }).join("");

      state.selected.clear();
      state.lastPreview = null;
      await loadItems();
      el("resultModal").classList.remove("hidden");
    } catch (err) {
      el("btnExecuteDelete").disabled = false;
      showToast(`删除失败：${err.message}`);
    }
  }

  function bindEvents() {
    el("scanForm").addEventListener("submit", handleStartScan);
    el("btnCancelScan").addEventListener("click", handleCancelScan);
    el("btnClearScanLog").addEventListener("click", clearScanLog);
    el("btnToggleScanPanel").addEventListener("click", () => {
      const body = el("scanPanelBody");
      const hidden = body.classList.toggle("hidden");
      el("btnToggleScanPanel").textContent = hidden ? "展开" : "收起";
    });
    el("btnFocusScanPath").addEventListener("click", () => {
      el("scanPanelBody").classList.remove("hidden");
      el("btnToggleScanPanel").textContent = "收起";
      el("scanRootPath").focus();
    });

    let searchTimer = null;
    el("searchInput").addEventListener("input", () => {
      clearTimeout(searchTimer);
      searchTimer = setTimeout(() => loadItems().catch((e) => showToast(e.message)), 200);
    });
    ["typeFilter", "statusFilter", "actionFilter", "riskFilter", "sortSelect"].forEach((id) => {
      el(id).addEventListener("change", () => loadItems().catch((e) => showToast(e.message)));
    });

    el("itemsBody").addEventListener("change", (ev) => {
      const target = ev.target;
      if (!target.classList.contains("row-check")) return;
      const p = target.dataset.path;
      if (target.checked) state.selected.add(p);
      else state.selected.delete(p);
      updateSelectionStats();
      syncCheckAllVisible();
    });

    el("itemsBody").addEventListener("click", (ev) => {
      const explainBtn = ev.target.closest(".btn-explain");
      if (explainBtn) {
        openExplain(explainBtn.dataset.path, false);
        return;
      }
      const folderBtn = ev.target.closest(".btn-view-folder");
      if (folderBtn) {
        openFolderModal(folderBtn.dataset.path);
      }
    });

    el("checkAllVisible").addEventListener("change", (ev) => {
      const checked = ev.target.checked;
      for (const it of state.items) {
        if (it.deleted || it.protected) continue;
        if (checked) state.selected.add(it.path);
        else state.selected.delete(it.path);
      }
      renderItems();
      updateSelectionStats();
    });

    el("btnSelectRecommended").addEventListener("click", () => {
      let added = 0;
      for (const it of state.items) {
        if (!it.deleted && !it.protected && it.action === "delete" && it.risk === "low") {
          state.selected.add(it.path);
          added++;
        }
      }
      renderItems();
      updateSelectionStats();
      showToast(added > 0 ? `已勾选 ${added} 个低风险推荐删除项` : "当前列表没有可勾选的低风险推荐项");
    });

    el("btnClearSelection").addEventListener("click", () => {
      state.selected.clear();
      renderItems();
      updateSelectionStats();
    });

    el("btnPreviewDelete").addEventListener("click", openPreviewModal);
    el("btnCloseExplain").addEventListener("click", closeExplain);
    el("explainBackdrop").addEventListener("click", closeExplain);
    el("btnRefreshExplain").addEventListener("click", () => {
      if (state.currentExplainPath) openExplain(state.currentExplainPath, true);
    });

    el("btnCloseFolderModal").addEventListener("click", closeFolderModal);
    el("btnFolderModalDone").addEventListener("click", closeFolderModal);

    el("btnClosePreview").addEventListener("click", () => el("previewModal").classList.add("hidden"));
    el("btnCancelPreview").addEventListener("click", () => el("previewModal").classList.add("hidden"));
    el("btnProceedConfirm").addEventListener("click", openConfirmModal);

    el("highRiskCheckbox").addEventListener("change", (ev) => {
      el("btnExecuteDelete").disabled = !ev.target.checked;
    });
    el("btnCloseConfirm").addEventListener("click", () => el("confirmModal").classList.add("hidden"));
    el("btnCancelConfirm").addEventListener("click", () => el("confirmModal").classList.add("hidden"));
    el("btnExecuteDelete").addEventListener("click", executeDelete);

    el("btnCloseResult").addEventListener("click", () => el("resultModal").classList.add("hidden"));
    el("btnDoneResult").addEventListener("click", () => el("resultModal").classList.add("hidden"));
  }

  async function init() {
    bindEvents();
    try {
      state.meta = await apiGet("/api/meta");
      renderMeta();
      await loadItems();
      connectScanWS();
      if (!state.meta.scanLoaded) {
        el("scanRootPath").focus();
      }
    } catch (err) {
      el("itemsBody").innerHTML = `<tr><td colspan="8" class="empty-cell">初始化失败：${escapeHtml(err.message)}</td></tr>`;
    }
  }

  init();
})();
