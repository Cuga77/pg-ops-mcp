"use strict";

const $ = (selector) => document.querySelector(selector);
const icons = {
  code: "M7 6l-6 6 6 6m10-12 6 6-6 6M14 3l-4 18",
  lock: "M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3m-4 4v3",
  activity: "M2 12h5l4-9 4 18 3-9h4",
  queue: "M3 5h14m-14 7h18M3 19h11",
  full: "M3 9V3h6m6 0h6v6M3 15v6h6m6 0h6v-6",
  play: "M6 4l13 8-13 8z",
  refresh: "M20 5v6h-6m6 0a8 8 0 1 0-2 7",
};
function icon(name, size = 18) {
  return `<svg width="${size}" height="${size}" viewBox="0 0 24 24" fill="none" stroke="currentColor"
    stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><path d="${icons[name]}"/></svg>`;
}
document.querySelectorAll("i[data-icon]").forEach((el) => (el.innerHTML = icon(el.dataset.icon)));
const esc = (value) => String(value).replaceAll("&", "&amp;").replaceAll("<", "&lt;").replaceAll(">", "&gt;");
const num = (n, digits = 0) =>
  n.toLocaleString("ru-RU", { minimumFractionDigits: digits, maximumFractionDigits: digits });
const empty = (name, title, help) =>
  `<div class="empty"><i>${icon(name, 32)}</i><h2>${title}</h2><p>${help}</p></div>`;
const note = (value, title, help) =>
  `<div class="note"><strong>${value}</strong><div><h3>${title}</h3><p>${help}</p></div></div>`;

function matrix(n, max, index) {
  const lit = max ? Math.ceil((200 * n) / max) : 0;
  const rows = Math.floor(lit / 50) * 10;
  const tail = (lit % 50) * 10;
  return `<svg class="matrix" viewBox="0 0 500 38">
    <title>Одна ячейка ≈ ${num(max / 200, 1)} обращений. Округление вверх.</title>
    <defs>
      <pattern id="cells${index}" patternUnits="userSpaceOnUse" width="10" height="10">
        <rect width="7.5" height="7.5" rx="1.6" fill="white"/>
      </pattern>
      <mask id="grid${index}"><rect width="500" height="40" fill="url(#cells${index})"/></mask>
    </defs>
    <g mask="url(#grid${index})">
      <rect width="500" height="40" fill="#343844"/>
      <path d="M0 0 H500 V${rows} H${tail} v10 H0 Z" fill="currentColor"/>
    </g>
  </svg>`;
}

const tabs = {
  history: [
    "01 / 03   ·   Личный кабинет",
    "Почему долго открываются мои заказы?",
    "На странице три запроса. Найдите самый затратный и проверьте, ускорит ли его индекс.",
    historyReport,
  ],
  locks: [
    "02 / 03   ·   Платёж",
    "Почему оплата не меняет статус заказа?",
    "Два процесса меняют один заказ. Узнайте, какой из них мешает записать оплату.",
    lockReport,
  ],
  broker: [
    "03 / 03   ·   Доставка",
    "Где застряли заказы по пути на склад?",
    "Проследите путь партии в JetStream. Узнайте, получил ли склад заказы и подтвердил ли приём.",
    warehouseReport,
  ],
};

function evidence(data) {
  const tools = [...new Set(data.calls.map((c) => c.tool))];
  return `<div class="evidence">Как это узнали ${tools.map((t) => `<button data-tool="${esc(t)}">${esc(t)} ↗</button>`).join("")}</div>`;
}

function measured(data) {
  const stats = data.calls.find((c) => c.tool === "inspect_slow_queries").result;
  const access = data.calls.find((c) => c.tool === "explain_query");
  const plan = access.result[0].Plan;
  const history = stats.find((row) => row.query.includes("WHERE user_id"));
  const profile = stats.find((row) => row.query.includes("FROM users"));
  const status = stats.find((row) => row.query.includes("SELECT status FROM orders"));
  const traffic = [
    ["История заказов", history],
    ["Профиль клиента", profile],
    ["Статус заказа", status],
  ];
  if (traffic.some(([, row]) => !row)) throw new Error("Missing page statistics");
  traffic.sort((a, b) => b[1].total_exec_ms - a[1].total_exec_ms);
  const total = traffic.reduce((sum, [, row]) => sum + row.total_exec_ms, 0);
  return {
    history,
    traffic,
    total,
    plan,
    sql: access.arguments.sql,
    blocks: plan["Shared Hit Blocks"] + plan["Shared Read Blocks"],
  };
}

function historyReport(data) {
  const before = measured(data.baseline ?? data);
  if (!data.baseline) {
    const { plan, history, traffic, total, sql } = before;
    const share = (ms) => (total ? (100 * ms) / total : 0);
    const bars = traffic
      .map(
        ([label, row]) => `<div class="metric">
      <div class="row"><span>${label}</span><b>${num(row.total_exec_ms, 2)} мс</b></div>
      <svg class="bar" width="100%" aria-hidden="true"><rect fill="currentColor" height="100%" width="${share(row.total_exec_ms)}%"/></svg>
    </div>`,
      )
      .join("");
    const full = plan["Node Type"] === "Seq Scan";
    return (
      `<div class="grid">
      <article><h2>Куда уходит время базы</h2>
      <p>Суммарное время · по ${num(history.calls)} вызовов каждого запроса</p>${bars}</article>
      <article class="amber">
        <div class="row"><h2>Поиск заказов</h2><span class="badge">${esc(plan["Node Type"])}</span></div>
        <div class="big">${num(plan["Rows Removed by Filter"] ?? 0)}</div>
        <div class="muted">строк отсеяно, чтобы вернуть ${num(plan["Actual Rows"])} заказов</div>
        <pre>${esc(sql)}</pre>
      </article>
    </div>` +
      note(
        num(share(history.total_exec_ms), 1) + " %",
        "Доля поиска заказов в общем времени трёх запросов",
        (full ? "PostgreSQL просматривает всю таблицу. " : "") +
          "Нажмите «Проверить индекс». Стенд повторит те же запросы с индексом по клиенту.",
      )
    );
  }
  const after = measured(data);
  const max = Math.max(before.blocks, after.blocks);
  const cards = [before, after]
    .map(
      ({ plan, history, blocks }, i) => `
    <article class="${i ? "green" : ""}">
      <div class="row"><h2>${i ? "С индексом" : "Без индекса"}</h2><span class="badge">${esc(plan["Node Type"])}</span></div>
      <div class="big">${num(history.mean_exec_ms, 3)}<small>мс</small></div>
      <div class="muted">Поиск заказов · среднее за ${num(history.calls)} вызовов</div>
      <div class="row detail"><span>Обращения к буферам за один поиск</span><b>${num(blocks)}</b></div>
      ${matrix(blocks, max)}
    </article>`,
    )
    .join("");
  const same = JSON.stringify(data.orders) === JSON.stringify(data.baseline.orders);
  const a = before.history.mean_exec_ms,
    b = after.history.mean_exec_ms;
  const change = a ? num(Math.abs((100 * (a - b)) / a), 1) + " %" : "";
  const title = !same
    ? "Состав заказов изменился"
    : !a
      ? "Исходное время ниже точности измерения"
      : a === b
        ? "Среднее время совпало"
        : `Время запроса ${a > b ? "сократилось" : "выросло"} на ${change}`;
  return (
    `<div class="grid">${cards}</div>` +
    note(
      same ? "✓" : "!",
      title,
      (same ? `Проверили ID и суммы заказов. Совпали все ${data.orders.length} записей. ` : "") +
        "Стенд удалил временный индекс после замера.",
    ) +
    `<details><summary>Как проверяли результат</summary><pre>${esc(before.sql)}\n${esc(data.ddl)}</pre>
     <p>Сравниваем среднее время выполнения SQL из статистики базы. Обращения к буферам получены отдельным вызовом EXPLAIN ANALYZE. Время сети и создания индекса в расчёт не входит.</p></details>`
  );
}

function lockReport(data, report) {
  const lock = report.active_locks[0];
  const previous = data.calls.length > 1 && data.calls[0].result.active_locks[0];
  if (!lock && !previous)
    return empty(
      "lock",
      "Сейчас никто не ждёт",
      "Нажмите «Воспроизвести зависание». Одна транзакция удержит заказ, вторая попробует записать оплату.",
    );
  const pair = lock || previous;
  const wait = pair.blocked_wait_sec == null ? "—" : num(pair.blocked_wait_sec, 1) + " с";
  if (!lock) {
    const confirmed = data.updated === 1 && report.active_locks.length === 0;
    return (
      `<div class="grid"><article><h2>До освобождения</h2><div class="big">${wait}</div>
      <p>Процесс ${pair.blocked_pid} ждал завершения транзакции ${pair.blocking_pid}.</p></article>
      <article class="green"><h2>Повторная проверка MCP</h2><div class="big">${num(report.active_locks.length)}</div><p>Ожиданий блокировок в базе</p></article></div>` +
      note(
        confirmed ? "✓" : "!",
        confirmed
          ? `Статус заказа № ${data.releasedID} удалось обновить`
          : "Ожидание исчезло. Обновление не подтверждено",
        confirmed
          ? "После освобождения строки запрос оплаты обновил одну запись. Стенд откатил тестовое изменение."
          : "Проверьте оба ответа MCP.",
      )
    );
  }
  return (
    `<div class="grid">
    <article><div class="row"><h2>Удерживает заказ</h2><span class="badge">${esc(pair.blocking_state)}</span></div>
      <div class="big">PID ${pair.blocking_pid}</div>
      <p>Изменил заказ № ${data.lockedID} и оставил транзакцию открытой.</p>
      <pre>${esc(pair.blocking_query)}</pre></article>
    <article class="amber"><h2>Ждёт записи оплаты</h2><div class="big">PID ${pair.blocked_pid}</div>
    <p>Пытается изменить ту же строку в таблице orders.</p><pre>${esc(pair.blocked_query)}</pre></article>
    </div>` +
    note(
      wait,
      `Процесс ${pair.blocked_pid} ждёт процесс ${pair.blocking_pid}`,
      "Нажмите «Освободить заказ». Стенд откатит первую транзакцию, затем MCP проверит ожидания. Через минуту стенд сделает откат автоматически.",
    )
  );
}

function warehouseReport(data, report) {
  const stream = report.streams[0],
    worker = stream?.consumers[0];
  if (!worker) return empty("queue", "Обработчик не найден", "Проверьте поток ORDERS и обновите данные.");
  const total = stream.messages,
    waiting = worker.num_pending,
    inflight = worker.num_ack_pending;
  const confirmed = total - waiting - inflight;
  const columns = [
    ["В очереди", waiting, "Склад ещё не забрал"],
    ["На складе", inflight, "Нет подтверждения"],
    ["Принято", confirmed, "Получено подтверждение"],
  ];
  const cards = columns
    .map(
      ([label, n, desc], i) => `<article class="${["", "amber", "green"][i]}">
    <h2>${label}</h2><div class="big">${num(n)}</div><p>${desc}</p>
    <svg class="bar" width="100%" aria-hidden="true"><rect fill="currentColor" height="100%" width="${total ? (100 * n) / total : 0}%"/></svg>
    </article>`,
    )
    .join("");
  let title = "Очередь пуста",
    help = "Отправьте партию на склад. Стенд опубликует событие для каждого заказа.";
  if (waiting) {
    title = "События ещё в очереди";
    help =
      "MCP видит недоставленные сообщения. Нажмите «Забрать из очереди», чтобы запустить обработчик склада.";
  } else if (inflight) {
    title = "Склад получил события, но не подтвердил приём";
    help =
      "Доставка завершена. Обработчик ещё не отправил ACK. Нажмите «Подтвердить приём» и проверьте оба счётчика.";
  } else if (total) {
    title = "Все события подтверждены";
    help = "Обе очереди пусты. События остаются в потоке ORDERS. Чтобы повторить опыт, сбросьте партию.";
  }
  return (
    `<div class="flow">${cards}</div>` +
    note(`${confirmed} / ${total}`, title, help) +
    `<p class="muted">${esc(stream.name)} → ${esc(worker.consumer)} · Подтверждено = всего − в очереди − без подтверждения.</p>`
  );
}

const dialog = $("dialog");
const output = $("#result");
const field = (form, name) => $("#" + form).elements.namedItem(name);
const views = new Map();
const pending = new Set();
let tab,
  dialogCalls,
  polling = false;
let queue = Promise.resolve();

function text(el, value) {
  if (el.textContent !== value) el.textContent = value;
}

// Only the result contains generated markup. Keep matching nodes (including
// the SVG charts and selected SQL text) when a measurement changes.
function updateResult(parent, next) {
  const nodes = [...next.childNodes];
  for (const [i, node] of nodes.entries()) {
    const current = parent.childNodes[i];
    if (!current) parent.append(node);
    else if (current.isEqualNode(node)) continue;
    else if (current.nodeName !== node.nodeName) current.replaceWith(node);
    else if (current.nodeType === Node.TEXT_NODE) {
      if (current.data !== node.data) current.data = node.data;
    } else {
      for (const attr of [...current.attributes]) {
        if (!node.hasAttribute(attr.name)) current.removeAttribute(attr.name);
      }
      for (const { name, value } of node.attributes) {
        if (current.getAttribute(name) !== value) current.setAttribute(name, value);
      }
      updateResult(current, node);
    }
  }
  while (parent.childNodes.length > nodes.length) parent.lastChild.remove();
}

function parameters(action) {
  const values = { action };
  if (action === "diagnose" || action === "index") {
    values.id = field("history", "id").valueAsNumber;
    values.count = field("history", "count").valueAsNumber;
  }
  if (action === "block") values.id = field("locks", "id").valueAsNumber;
  if (action === "publish") values.count = field("broker", "count").valueAsNumber;
  return values;
}

function draftChanged(view) {
  const current = parameters("diagnose");
  return view?.params?.id !== current.id || view.params.count !== current.count;
}

function controls() {
  const view = views.get(tab);
  const data = view?.data;
  const report = data?.calls.at(-1).result;
  const busy = pending.has(tab);
  let caption = "",
    next,
    disabled = {};
  if (tab === "history") {
    const changed = draftChanged(view);
    if (data) caption = `Клиент № ${view.params.id} · открытий страницы — ${view.params.count}`;
    disabled.index = changed || !data;
    next = changed || !data || data.baseline ? "diagnose" : "index";
  } else if (tab === "locks") {
    const id = field("locks", "id");
    const lock = data?.lockedID;
    if (id.disabled !== !!lock) id.disabled = !!lock;
    if (lock && id.valueAsNumber !== lock) id.value = lock;
    disabled = { block: !!lock, release: !lock };
    next = lock ? "release" : "block";
    caption = lock ? "Идёт ожидание · обновление раз в секунду" : "Ожидания в PostgreSQL";
  } else {
    const stream = report?.streams[0],
      worker = stream?.consumers[0];
    const count = field("broker", "count");
    const active = !!stream?.messages;
    if (count.disabled !== active) count.disabled = active;
    if (active && count.valueAsNumber !== stream.messages) count.value = stream.messages;
    disabled = {
      publish: active,
      fetch: !worker?.num_pending,
      ack: !worker?.num_ack_pending,
      purge: !active,
    };
    next = !active ? "publish" : worker?.num_pending ? "fetch" : worker?.num_ack_pending ? "ack" : "purge";
    caption = active ? `Событий в потоке ORDERS · ${num(stream.messages)}` : "Поток ORDERS";
  }
  for (const btn of document.querySelectorAll("#" + tab + " button")) {
    const inactive = busy || !!disabled[btn.value];
    if (btn.disabled !== inactive) btn.disabled = inactive;
    btn.classList.toggle("primary", btn.value === next);
  }
  const stale = !!data && (!!view.error || (tab === "history" && draftChanged(view)));
  if (stale) caption = "Предыдущий замер · " + caption;
  if (busy) caption = caption ? caption + " · проверяем…" : "Запрос к MCP…";
  text($("#caption"), caption);
  $("#caption").classList.toggle("changed", stale);
  if ($("#raw").disabled !== !data) $("#raw").disabled = !data;
  if (busy) output.setAttribute("aria-busy", "true");
  else if (output.hasAttribute("aria-busy")) output.removeAttribute("aria-busy");
}

function display() {
  const view = views.get(tab);
  const data = view?.data;
  if (data) {
    const template = document.createElement("template");
    template.innerHTML = tabs[tab][3](data, data.calls.at(-1).result) + evidence(data);
    updateResult(output, template.content);
  } else output.replaceChildren();
  text($("#updated"), view?.time || "");
  text(
    $("#source"),
    !data
      ? ""
      : tab === "broker"
        ? "NATS JetStream · observer"
        : `PostgreSQL ${data.version} · ${num(data.rows)} заказов · ops_reader`,
  );
  text($("#error"), view?.error || "");
  if ($("#error").hidden !== !view?.error) $("#error").hidden = !view?.error;
  controls();
}

async function request(params) {
  if (location.protocol === "file:")
    throw new Error("Запустите make demo и откройте http://127.0.0.1:8787 в браузере.");
  const response = await fetch("/api/run", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(params),
    signal: AbortSignal.timeout(20000),
  });
  if (!response.ok) throw new Error((await response.text()).trim());
  const raw = await response.text();
  // PostgreSQL query IDs may exceed the safe integer range of JavaScript.
  return JSON.parse(raw, (key, value, ctx) => (key === "query_id" && ctx?.source ? ctx.source : value));
}

// The lab accepts one experiment at a time. Queue explicit actions behind a
// running poll, but skip a queued automatic refresh if its tab was closed.
function run(action, mode = "manual") {
  const name = tab;
  const poll = mode === "poll";
  if (pending.has(name) || (poll && polling)) return;
  if (poll) polling = true;
  const params = parameters(action);
  const original = views.get(name)?.data;
  if (!poll) {
    pending.add(name);
    controls();
  }
  queue = queue
    .then(async () => {
      try {
        if (mode !== "manual" && name !== tab) return;
        const data = await request(params);
        if (action === "index") data.baseline = original.baseline ?? original;
        views.set(name, { data, params, time: "Обновлено в " + new Date().toLocaleTimeString("ru-RU") });
        text($("#status"), "MCP подключён");
        if (!$("#status").classList.contains("live")) $("#status").classList.add("live");
      } catch (error) {
        const message =
          error instanceof TypeError
            ? "Нет ответа от стенда. Проверьте, что make demo запущен, и повторите запрос."
            : error.message;
        views.set(name, { ...views.get(name), error: message });
        if (
          error instanceof TypeError ||
          error.name === "TimeoutError" ||
          !$("#status").classList.contains("live")
        ) {
          text($("#status"), error instanceof TypeError ? "Нет связи" : "Ошибка запроса");
          $("#status").classList.remove("live");
        }
      } finally {
        if (poll) polling = false;
        else pending.delete(name);
        if (name === tab) display();
      }
    })
    .catch((error) => {
      console.error(error);
      text($("#error"), "Не удалось отобразить результат. Повторите запрос.");
      $("#error").hidden = false;
      controls();
    });
}

function openTab(name) {
  if (tab === name) return;
  if (tab) {
    $("#" + tab).hidden = true;
    $("nav [aria-current]").removeAttribute("aria-current");
  }
  tab = name;
  $("#" + name).hidden = false;
  $('nav [data-tab="' + name + '"]').setAttribute("aria-current", "page");
  const [step, title, desc] = tabs[name];
  text($("#step"), step);
  text($("h1"), title);
  text($("#intro p"), desc);
  display();
  if (name !== "history") run(name, "auto");
  else if (!views.has(name) && $("#history").checkValidity()) run("diagnose", "auto");
}

function showCall() {
  const call = dialogCalls[$("dialog select").selectedIndex];
  text(
    $("dialog p"),
    {
      inspect_slow_queries:
        "MCP читает pg_stat_statements. Поле total_exec_ms показывает время всех вызовов запроса, mean_exec_ms — среднее за вызов.",
      explain_query:
        "MCP запрашивает у PostgreSQL фактический план. Node Type показывает способ поиска, Actual Rows — число полученных строк. Shared Hit Blocks и Shared Read Blocks вместе дают число обращений к буферам.",
      check_locks_and_bloat:
        "MCP показывает, кто кого ждёт. В active_locks поле blocked_pid указывает на ожидающий процесс, blocking_pid — на процесс, который его задерживает.",
      inspect_broker_lag:
        "MCP опрашивает JetStream от имени наблюдателя. num_pending показывает недоставленные сообщения, num_ack_pending — полученные без подтверждения.",
    }[call.tool],
  );
  $("dialog pre").textContent = JSON.stringify(call, null, 2);
  $("dialog pre").scrollTop = 0;
}
function openCalls(tool) {
  const { data } = views.get(tab);
  dialogCalls = data.baseline ? [...data.baseline.calls, ...data.calls] : data.calls;
  const select = $("dialog select");
  select.hidden = dialogCalls.length === 1;
  select.replaceChildren(
    ...dialogCalls.map((c, i) => {
      const phase = tab === "history" ? (i < 2 ? "До индекса" : "С индексом") : i === 0 ? "До" : "После";
      return new Option(phase + " · " + c.tool, i);
    }),
  );
  select.selectedIndex = tool ? dialogCalls.findLastIndex((c) => c.tool === tool) : 0;
  showCall();
  dialog.showModal();
}
$("#raw").onclick = () => openCalls();
output.onclick = (event) => {
  const button = event.target.closest("[data-tool]");
  if (button) openCalls(button.dataset.tool);
};
$("dialog select").onchange = showCall;
$("#close").onclick = () => dialog.close();
$("#full").hidden = !document.fullscreenEnabled;
$("#full").onclick = () =>
  document.fullscreenElement ? document.exitFullscreen() : document.documentElement.requestFullscreen();
$("nav").onclick = (event) => {
  const btn = event.target.closest("button");
  if (btn) openTab(btn.dataset.tab);
};
document.querySelectorAll("form").forEach((form) => {
  form.onsubmit = (event) => {
    event.preventDefault();
    run(event.submitter?.value || tab);
  };
});
$("#history").oninput = controls;
setInterval(() => {
  if (tab === "locks" && views.get(tab)?.data?.lockedID && !dialog.open && !document.hidden)
    run("locks", "poll");
}, 1000);
openTab("history");
