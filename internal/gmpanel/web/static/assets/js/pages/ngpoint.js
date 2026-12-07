// ngpoint.js —— 内功点数（计算器，独立功能；不属于 GM 控制台）：按门派 / 势力
// 列出全部内功，每门一个层数文本框，按填的层数实时算内功点数（Σ 单门点数，
// 即内功等级）与阴 / 阳 / 太极三才等级。不需要目标角色：数据是 world 的内功
// 目录（gm ngbooks 整份取回一次，S.loadNgBooks 常驻），求和全在浏览器里做——
// 口径与 gm ngpoint <who> 同源（单门点数查 varprop 表；阵营与江湖翻倍位由
// world 按当前开关算好随行下发，这里只做加法）。
//
// 「载入已学内功」把某个角色当前的各门层数填进文本框（gm ngpoint <who> 的逐书
// 行），再在此基础上改层数试算。从 GM 控制台「武学与修炼」的入口进来时带着
// 那边选的目标（App.ngPointLoad），落页即载入。
(function () {
  "use strict";
  const { h, icon, btn, card } = UI;

  // 各门层数（configID → 文本框原样输入）：模块级，切页再回来不丢
  let levels = {};
  let loadedFrom = ""; // 上次载入的角色名（空 = 手工试算）
  let filterText = "";

  const DANGER = { style: "color:var(--danger)" };

  Pages.ngpoint = {
    title: "内功点数",
    desc: "内功点数计算器：设各门内功层数，实时算总点数与阴 / 阳 / 太极三才等级",
    icon: "gauge",
    mount(view) {
      const root = h("div", { class: "page fill" });
      view.appendChild(root);

      /* ---- 合计 ---- */
      const totalV = h("div", { class: "kpi-value", style: "font-size:24px" }, ["0"]);
      const countV = h("div", { class: "kpi-value" }, ["0 门"]);
      const countSub = h("div", { class: "kpi-sub" }, ["填各门层数即入算"]);
      const campSub = h("div", { class: "kpi-sub" });
      const yinV = h("div", { class: "kpi-value" }, ["0"]);
      const yangV = h("div", { class: "kpi-value" }, ["0"]);
      const taijiV = h("div", { class: "kpi-value" }, ["0"]);
      const kpi = (label, valueEl, sub) => h("div", { class: "kpi", style: "flex:1 1 0" }, [h("div", { class: "kpi-label" }, [label]), valueEl, sub]);
      root.appendChild(card({ noHead: true, flush: true, body: h("div", { style: "display:flex" }, [
        kpi("内功点数", totalV, h("div", { class: "kpi-sub" }, ["Σ 单门点数（单倍）＝ 内功等级"])),
        kpi("已修", countV, countSub),
        kpi("阴", yinV, campSub),
        kpi("阳", yangV),
        kpi("太极", taijiV),
      ]) }).el);

      /* ---- 工具条：载入角色 / 清空 / 筛选 ---- */
      const target = h("input", { class: "inp mono", placeholder: "角色名（载入其已学内功的层数）", style: "width:250px", value: Pages.gm.getTarget(), autocomplete: "off", "aria-label": "角色名" });
      const srcHint = h("span", { class: "hint" });
      const ruleHint = h("span", { class: "hint" });
      const filter = h("input", { class: "inp", placeholder: "筛选内功（名称 / configID / 门派）", style: "width:250px", value: filterText, autocomplete: "off", "aria-label": "筛选内功" });
      filter.addEventListener("input", () => {
        filterText = filter.value;
        refreshAll();
      });
      root.appendChild(card({ noHead: true, tight: true, body: h("div", {}, [
        h("div", { class: "toolbar", style: "gap:8px;flex-wrap:wrap" }, [
          h("span", { class: "dim", style: "font-size:12px" }, ["载入"]),
          target,
          btn("载入已学内功", { icon: "download", sm: true, onClick: loadRole }),
          btn("清空层数", { icon: "trash", sm: true, cls: "btn-ghost", onClick: () => {
            levels = {};
            loadedFrom = "";
            syncInputs();
            recalc();
          } }),
          srcHint,
          h("span", { class: "grow" }),
          h("span", { class: "dim", style: "font-size:12px" }, ["筛选"]),
          filter,
        ]),
        h("div", { style: "margin-top:6px" }, [ruleHint]),
      ]) }).el);

      /* ---- 目录 → 分组卡片（各自滚动，合计与工具条固定在上方） ---- */
      const listBox = h("div", { style: "flex:1 1 0;min-height:120px;overflow:auto" });
      root.appendChild(listBox);
      const rowRefs = []; // { book, input, pointEl }
      const schoolRefs = []; // { books, subEl }
      const bookOf = (id) => S.ngBooks && S.ngBooks.books.find((b) => b.id === id);

      function renderList() {
        rowRefs.length = 0;
        schoolRefs.length = 0;
        if (!S.ngBooks) {
          const err = S.ngBooksError;
          listBox.replaceChildren(h("div", { class: "page" }, [
            UI.empty(err ? "内功目录取不到：" + err : "加载内功目录…", err ? "circle-alert" : "grad"),
            err ? h("div", { style: "text-align:center" }, [btn("重试", { icon: "refresh", sm: true, onClick: () => {
              S.ngBooksError = "";
              renderList();
              S.loadNgBooks().then(refreshAll);
            } })]) : null,
          ]));
          return;
        }
        const q = filterText.trim().toLowerCase();
        const match = (b) => !q || (b.name + " " + b.id + " " + b.schoolName + " " + b.school).toLowerCase().includes(q);
        const kids = [];
        for (const section of S.groupNgBooks(S.ngBooks.books)) {
          const schools = section.schools.map((sc) => ({ school: sc.school, name: sc.name, books: sc.books.filter(match) })).filter((sc) => sc.books.length);
          if (!schools.length) continue;
          const total = schools.reduce((n, sc) => n + sc.books.length, 0);
          kids.push(h("div", { class: "section-title", style: "margin:0 14px" }, [icon("sword", "sm"), section.kind, h("span", { class: "hint", style: "margin-left:8px" }, [schools.length + " 家 · " + total + " 门"])]));
          for (const sc of schools) kids.push(schoolCard(sc));
        }
        listBox.replaceChildren(h("div", { class: "page" }, kids.length ? kids : UI.empty("没有匹配的内功", "search")));
      }

      // schoolCard 一个门派 / 势力一张卡：卡头带小计与「满层 / 清空」，卡体是内功表
      function schoolCard(sc) {
        const subEl = h("span", { class: "dim mono", style: "font-size:12px" });
        const t = UI.table([{ title: "内功" }, { title: "configID", cls: "mono" }, { title: "层数" }, { title: "点数", cls: "num" }]);
        t.setRows(sc.books.map(bookRow));
        schoolRefs.push({ books: sc.books, subEl });
        return card({
          title: sc.name,
          sub: (sc.name !== sc.school ? sc.school + " · " : "") + sc.books.length + " 门",
          actions: [
            subEl,
            btn("满层", { icon: "check", sm: true, cls: "btn-ghost", title: "本门内功全部设为满层", onClick: () => setLevels(sc.books, (b) => String(b.max)) }),
            btn("清空", { icon: "trash", sm: true, cls: "btn-ghost", title: "清空本门内功的层数", onClick: () => setLevels(sc.books, () => "") }),
          ],
          flush: true,
          body: t.el,
        }).el;
      }

      // bookRow 一门内功：名称＋阵营 / configID / 层数文本框（满层上限） / 该层点数
      function bookRow(book) {
        const name = book.name || book.id;
        const input = h("input", { class: "inp mono", style: "width:64px;text-align:center", inputmode: "numeric", autocomplete: "off", placeholder: "0–" + book.max, value: levels[book.id] || "", "aria-label": "层数 " + name });
        input.addEventListener("input", () => {
          levels[book.id] = input.value;
          recalc();
        });
        const pointEl = h("span");
        rowRefs.push({ book, input, pointEl });
        return h("tr", {}, [
          h("td", {}, [h("b", {}, [name]), " ", h("span", { class: "dim", style: "font-size:11px" }, [book.camp === "-" ? "未归类" : book.camp])]),
          h("td", { class: "mono dim" }, [book.id]),
          h("td", {}, [input, h("span", { class: "dim", style: "margin-left:6px" }, ["/ " + book.max])]),
          h("td", { class: "num" }, [pointEl]),
        ]);
      }

      // setLevels 批量改一组内功的层数（valueOf 回空串＝清掉这门），再回填文本框
      function setLevels(books, valueOf) {
        for (const b of books) {
          const v = valueOf(b);
          if (v) levels[b.id] = v;
          else delete levels[b.id];
        }
        syncInputs();
        recalc();
      }

      function syncInputs() {
        for (const r of rowRefs) r.input.value = levels[r.book.id] || "";
        srcHint.textContent = loadedFrom ? "当前基于 " + loadedFrom + " 的已学内功（可继续改层数试算）" : "";
      }

      // refreshAll 行集合变了（目录到手 / 筛选 / 载入角色）之后的整套：重建行 → 回填文本框 → 算一遍
      function refreshAll() {
        renderList();
        syncInputs();
        recalc();
      }

      // pointNodes 点数格：没修 — / 填错红字 / 该层点数（翻倍的书附三才口径的翻倍值）
      function pointNodes(book, st) {
        if (st.bad) return [h("span", DANGER, ["层数须为 1–" + book.max + " 的整数"])];
        if (!st.set) return [h("span", { class: "dim" }, ["—"])];
        if (st.point == null) return [h("span", DANGER, ["档缺"])];
        const kids = [h("b", {}, [String(st.point)])];
        if (book.doubled) kids.push(h("span", { class: "dim", style: "margin-left:6px" }, ["×2 → " + st.point * 2]));
        if (Number(String(levels[book.id]).trim()) > book.max) kids.push(h("span", { class: "dim", style: "margin-left:6px" }, ["超满层按 L" + book.max + " 计"]));
        return kids;
      }

      // recalc 合计 / 各门派小计 / 各行点数（纯前端，每次输入即算）
      function recalc() {
        if (!S.ngBooks) return;
        const agg = S.ngAggregate(S.ngBooks.books, levels);
        totalV.textContent = String(agg.total);
        countV.textContent = agg.count + " 门";
        countV.classList.toggle("ok", agg.count > 0);
        countSub.textContent = [agg.doubled ? "翻倍 " + agg.doubled + " 门" : "", agg.none ? "未归类 " + agg.none + " 分" : "", agg.bad ? agg.bad + " 处层数填错" : ""].filter(Boolean).join(" · ") || "填各门层数即入算";
        yinV.textContent = String(agg.yin);
        yangV.textContent = String(agg.yang);
        taijiV.textContent = String(agg.taiji);
        campSub.textContent = "三才等级 · 江湖×2=" + (S.ngBooks.mode || "?");
        ruleHint.textContent = "单门点数 = varprop 表 [MinVarPropNo+层−1].NeiGongLevel（超满层按满层计）；总点数 = Σ 单门点数（单倍）。三才等级 = 分阵营点数，按各门五行归阴 / 阳 / 太极，江湖内功按 world 开关翻倍（当前 江湖×2=" + (S.ngBooks.mode || "?") + "）——与 gm ngpoint <角色> 同口径。";
        for (const r of rowRefs) {
          const st = S.ngLevelState(r.book, levels[r.book.id]);
          r.input.classList.toggle("bad", st.bad);
          r.pointEl.replaceChildren(h("span", {}, pointNodes(r.book, st)));
        }
        for (const s of schoolRefs) {
          const a = S.ngAggregate(s.books, levels);
          s.subEl.textContent = a.count ? "已修 " + a.count + " 门 · " + a.total + " 分" : "";
        }
      }

      // loadRole 载入角色已学内功的层数（替换当前全部层数）
      async function loadRole() {
        const name = target.value.trim();
        if (!name) return UI.toast("先填角色名", "warn", "载入已学内功");
        let lines;
        try {
          lines = await S.gmRaw("gm ngpoint " + name);
        } catch (err) {
          return UI.toast((err && err.message) || String(err), "error", "载入已学内功");
        }
        const learned = S.parseNgLearned(lines);
        if (!learned.length) return UI.toast((lines && lines[0]) || "没有读到已学内功", "warn", "载入已学内功");
        const next = {};
        let unknown = 0;
        for (const b of learned) {
          if (S.ngBooks && !bookOf(b.id)) unknown++;
          else next[b.id] = String(b.level);
        }
        levels = next;
        loadedFrom = name;
        filterText = filter.value = ""; // 载入后看全量，免得筛掉的行像是没载入
        refreshAll();
        UI.toast("已载入 " + name + " 的 " + Object.keys(next).length + " 门内功层数" + (unknown ? "（" + unknown + " 门不在内功目录里）" : ""), "ok", "载入已学内功");
      }

      refreshAll();
      if (!S.ngBooks) S.loadNgBooks().then(refreshAll);
      // 从 GM 控制台「武学与修炼」的入口带目标进来：落页即载入那个角色
      if (App.ngPointLoad) {
        target.value = App.ngPointLoad;
        App.ngPointLoad = "";
        loadRole();
      }
    },
  };
})();
