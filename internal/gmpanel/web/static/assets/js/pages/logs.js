// logs.js —— 日志中心：左侧服务列表（状态 / 体积 / 异常行数）+ 右侧查看器
//（级别分段、关键字、tail 行数、暂停、回到底部、清屏、下载）。
// 左列表来自 /api/logs/summary；正文来自 /api/logs?name&tail（每拍重取，
// 级别 / 关键字过滤在前端做）。
(function () {
  "use strict";
  const { h, icon, btn, seg, svcDot } = UI;

  Pages.logs = {
    title: "日志中心",
    desc: "各服日志 tail · 级别 / 关键字过滤",
    icon: "scroll",
    mount(view, sub) {
      const root = h("div", { class: "page fill" });
      view.appendChild(root);
      const pick = () => (S.svc(sub) ? sub : S.svc("world") ? "world" : (S.services[0] && S.services[0].name) || "world");
      let cur = pick();
      let level = "all", kw = "", paused = false, stick = true;
      let tail = 400;
      let file = "", size = 0, loadErr = "";
      let applied = !sub; // 深链 #/logs/<name>：名单到位后生效一次，之后以用户点选为准
      // cleared 「清屏」后的状态：base = 清屏时（上次对齐时）的尾窗，lines = 之后新到
      // 的行（只显示这些）。尾窗按行数记跳过量不行——老行滚出窗口后计数就对不上。
      let cleared = null;
      const raw = {}; // 服务名 → 最近取到的原始行（切过滤条件不重取）

      /* ---- 左：服务列表 ---- */
      const side = h("div", { class: "log-side", style: "width:208px;flex:none;border-right:1px solid var(--border)" });

      /* ---- 右：查看器 ---- */
      const box = h("div", { class: "logbox", style: "flex:1" });
      const metaFile = h("span", { class: "grow" });
      const metaCount = h("span");
      const lvSeg = seg([{ id: "all", label: "全部" }, { id: "info", label: "INFO" }, { id: "warn", label: "WARN" }, { id: "err", label: "ERROR" }], "all", (id) => {
        level = id;
        render();
      });
      lvSeg.el.classList.add("danger");
      const search = h("input", { class: "inp mono", placeholder: "关键字过滤…", style: "width:200px", onInput: () => { kw = search.value.trim(); render(); } });
      const tailSel = h("select", { class: "sel", onchange: () => { tail = +tailSel.value; load(); } }, [200, 400, 1000, 2000].map((n) => h("option", { value: String(n) }, [n + " 行"])));
      tailSel.value = "400";
      const pauseBtn = btn("暂停", {
        icon: "pause",
        onClick: () => {
          paused = !paused;
          pauseBtn.replaceChildren(icon(paused ? "play" : "pause"), paused ? "继续" : "暂停");
          render();
        },
      });
      const bottomBtn = btn("回到底部", { icon: "arrow-down", onClick: () => { stick = true; box.scrollTop = box.scrollHeight; } });
      const clearBtn = btn("清屏", { icon: "trash", cls: "btn-ghost", title: "隐藏现有行，之后只显示新到的日志", onClick: () => { cleared = { base: (raw[cur] || []).slice(), lines: [] }; stick = true; render(); } });
      const dlBtn = btn("下载", {
        icon: "download", cls: "btn-ghost",
        onClick: () => {
          const lines = visibleRaw();
          const url = URL.createObjectURL(new Blob([lines.join("\n")], { type: "text/plain" }));
          const a = h("a", { href: url, download: cur + "-" + UI.fmtDate(Date.now()) + ".tail.log" });
          document.body.appendChild(a);
          a.click();
          a.remove();
          setTimeout(() => URL.revokeObjectURL(url), 1000); // 下载触发后释放
          UI.toast("已导出 " + lines.length + " 行", "ok", "下载日志");
        },
      });
      box.addEventListener("scroll", () => {
        stick = box.scrollTop + box.clientHeight >= box.scrollHeight - 30;
      });

      root.appendChild(h("section", { class: "card col", style: "flex-direction:row;flex:1;min-height:0" }, [
        side,
        h("div", { style: "flex:1;min-width:0;display:flex;flex-direction:column" }, [
          h("div", { class: "toolbar", style: "padding:8px 12px;border-bottom:1px solid var(--border)" }, [
            lvSeg.el, search, tailSel, h("span", { class: "grow" }), pauseBtn, bottomBtn, clearBtn, dlBtn,
          ]),
          h("div", { class: "log-meta" }, [icon("file", "xs"), metaFile, h("span", {}, [paused ? "⏸ 已暂停" : "● 自动 tail"]), metaCount]),
          box,
        ]),
      ]));

      // visibleRaw 当前显示的原始行（清屏后 = 新到的行；上限 2000 行，再多的丢最早的）
      const visibleRaw = () => (cleared ? cleared.lines : raw[cur] || []);

      function parsed() {
        return visibleRaw().map((l) => S.parseLogLine(l, cur));
      }

      function filtered() {
        let lines = parsed();
        if (level === "err") lines = lines.filter((l) => l.lv === "err");
        else if (level === "warn") lines = lines.filter((l) => l.lv === "warn" || l.lv === "err");
        else if (level === "info") lines = lines.filter((l) => l.lv === "info" || l.lv === "sys");
        if (kw) lines = lines.filter((l) => l.msg.includes(kw));
        return lines.slice(-tail);
      }

      function render() {
        const lines = filtered();
        const atBottom = stick || box.scrollTop + box.clientHeight >= box.scrollHeight - 30;
        const total = visibleRaw().length;
        if (!raw[cur]) {
          box.replaceChildren(UI.empty(loadErr || (S.services.length ? "读取中…" : "等待面板…"), loadErr ? "circle-alert" : "info"));
        } else if (!total) {
          box.replaceChildren(UI.empty(loadErr || (cleared ? "已清屏——等新日志到达" : "暂无日志——服务由面板托管启动时才落盘（观察模式下的服务日志在各自的启动窗口）"), "scroll"));
        } else {
          box.replaceChildren(UI.logLines(lines, { showSvc: false }));
        }
        metaFile.textContent = file ? file + " · " + UI.fmtBytes(size) : loadErr || "（没有日志文件）";
        metaCount.textContent = "显示 " + lines.length + " / " + total + " 行";
        if (atBottom) box.scrollTop = box.scrollHeight;
      }

      // load 取当前服务的尾部（原始行）；失败只记错误文本，列表照常刷新。尾窗
      // 没变就不重绘（每拍整表重建会打断正在选的日志文本）；resolve true = 跳过重绘。
      function load() {
        const name = cur;
        return S.loadLog(name, tail).then((d) => {
          if (name !== d.name) return false;
          const lines = d.lines || [];
          const same = raw[name] && raw[name].length === lines.length && file === (d.file || "") && size === (d.size || 0)
            && (!lines.length || raw[name][raw[name].length - 1] === lines[lines.length - 1]);
          if (same) return true;
          if (cleared && name === cur) {
            cleared.lines = cleared.lines.concat(S.appendedSince(cleared.base, lines));
            cleared.base = lines; // 基准前移到这一拍：下一拍只算比这拍新的行
            if (cleared.lines.length > 2000) cleared.lines.splice(0, cleared.lines.length - 2000);
          }
          raw[name] = lines;
          if (name !== cur) return false; // 等待期间已切到别的服务：错误 / 文件信息不串台
          file = d.file || "";
          size = d.size || 0;
          loadErr = "";
          return false;
        }, (e) => {
          if (name !== cur) return false;
          raw[name] = raw[name] || [];
          file = "";
          loadErr = e.message || String(e);
          return false;
        }).then((skip) => {
          if (!skip) render();
        });
      }

      function renderSide() {
        const rows = S.logSummary || S.services.map((s) => ({ name: s.name, size: 0, err: 0 }));
        if (!rows.length) return side.replaceChildren(h("div", { class: "hint", style: "padding:10px 12px" }, ["等待面板…"]));
        side.replaceChildren(h("div", { class: "card-hd", style: "min-height:40px;padding:0 12px" }, [h("h2", {}, [icon("scroll"), "服务"]), h("span", { class: "hd-r dim mono", style: "font-size:11px" }, [rows.length + " 个"])]));
        for (const r of rows) {
          const s = S.svc(r.name);
          side.appendChild(h("div", { class: "log-svc" + (r.name === cur ? " on" : ""), title: r.error || "", onClick: () => {
            if (cur === r.name) return;
            cur = r.name; cleared = null; stick = true; kw = ""; search.value = "";
            renderSide();
            load();
          } }, [
            h("span", { class: svcDot(s || r.name) }),
            h("span", { class: "nm" }, [r.name]),
            r.err ? h("span", { class: "errn", title: "ERROR 行数（尾部 400 行口径）" }, [String(r.err)]) : null,
            h("span", { class: "sz" }, [r.file ? UI.fmtBytes(r.size) : "无日志"]),
          ]));
        }
      }

      renderSide();
      load();
      return {
        refresh() {
          if (!applied && S.svc(sub)) {
            cur = sub;
            applied = true;
            cleared = null;
          }
          renderSide();
          if (!paused) return load();
        },
      };
    },
  };
})();
