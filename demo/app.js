"use strict";

const $ = (selector) => document.querySelector(selector);
const icons = {
  code: "M7 6l-6 6 6 6m10-12 6 6-6 6M14 3l-4 18",
  index: "M4 3v18m0-14h7m-7 10h7M11 4h9v6h-9zM11 14h9v6h-9z",
  lock: "M5 10h14v11H5zM8 10V7a4 4 0 0 1 8 0v3m-4 4v3",
  activity: "M2 12h5l4-9 4 18 3-9h4",
  queue: "M3 5h14m-14 7h18M3 19h11",
  full: "M3 9V3h6m6 0h6v6M3 15v6h6m6 0h6v-6",
  play: "M6 4l13 8-13 8z",
  refresh: "M20 5v6h-6m6 0a8 8 0 1 0-2 7",
  plus: "M4 12h16M12 4v16",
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

const examples = [
  "SELECT id, status, amount_cents FROM orders WHERE id = 17",
  "SELECT status, SUM(amount_cents) FROM orders GROUP BY status",
  "SELECT users.email, orders.amount_cents FROM users\nJOIN orders ON orders.user_id = users.id WHERE users.id = 42",
  "DELETE FROM orders WHERE id = 17",
];
const tabs = {
  compare: [
    "Как индекс меняет поиск",
    "Выберите одного клиента или диапазон. Сравните время и число обращений к буферам PostgreSQL.",
    "explain_query",
    comparison,
  ],
  slow: [
    "Куда уходит время базы",
    "Запустите поиск по тексту, расчёт выручки и поиск по ключу. Отфильтруйте запросы по среднему времени.",
    "inspect_slow_queries",
    slow,
  ],
  locks: [
    "Кто задержал заказ",
    "Две транзакции попробуют изменить один заказ. Найдите блокирующий процесс и откатите обе транзакции.",
    "check_locks_and_bloat",
    locks,
  ],
  broker: [
    "Отставание обработчика",
    "Отправьте события в JetStream, получите часть из них и подтвердите обработку. Следите за очередью на каждом шаге.",
    "inspect_broker_lag",
    broker,
  ],
  sql: [
    "Проверка своего SQL",
    "Введите запрос или выберите пример. MCP проверит его и запросит у PostgreSQL план без выполнения запроса.",
    "explain_query",
    sql,
  ],
};

function spark(times, index) {
  const max = Math.max(...times),
    min = Math.min(...times);
  const pts = times.map((t, i) => [
    (i * 140) / (times.length - 1),
    max === min ? 24 : 44 - (38 * (t - min)) / (max - min),
  ]);
  return `<svg class="spark" viewBox="0 0 140 52" role="img" aria-label="Замеры в миллисекундах">
    <title>${times.map((t) => num(t, 3)).join(" · ")} мс</title>
    <defs><linearGradient id="area${index}" x2="0" y2="1"><stop stop-color="currentColor" stop-opacity=".25"/><stop offset="1" stop-color="currentColor" stop-opacity="0"/></linearGradient></defs>
    <polygon fill="url(#area${index})" points="0,52 ${pts.join(" ")} 140,52"/>
    <polyline fill="none" stroke="currentColor" stroke-width="2" points="${pts.join(" ")}"/>
    ${pts.map(([x, y]) => `<circle cx="${x}" cy="${y}" r="3" fill="currentColor"/>`).join("")}</svg>`;
}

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

function series(calls) {
  const plans = calls.map((c) => c.result[0]);
  const times = plans.map((p) => p["Execution Time"]);
  const time = [...times].sort((a, b) => a - b)[Math.floor(times.length / 2)];
  const plan = plans[times.indexOf(time)].Plan;
  const blocks = plan["Shared Hit Blocks"] + plan["Shared Read Blocks"];
  return { times, time, plan, blocks };
}

function comparison(data) {
  const half = data.calls.length / 2;
  const pair = [series(data.calls.slice(0, half)), series(data.calls.slice(half))];
  const [before, after] = pair;
  const max = Math.max(before.blocks, after.blocks);
  const cards = pair
    .map(
      ({ times, time, plan, blocks }, i) => `
    <article class="${i ? "green" : ""}">
      <div class="row"><h2>${i ? "С индексом" : "Без индекса"}</h2><span class="badge">${esc(plan["Node Type"])}</span></div>
      <div class="row measure">
        <div><div class="big">${num(time, 3)}<small>мс</small></div><div class="muted">Медиана · ${half} замеров</div></div>
        ${spark(times, i)}
      </div>
      <div class="row muted">Обращения к буферам<b>${num(blocks)}</b></div>
      ${matrix(blocks, max, i)}
      <div class="row detail"><span>Получено строк <b>${num(plan["Actual Rows"])}</b></span>
        ${
          plan["Heap Fetches"] != null
            ? `<span>Обращений к таблице <b>${num(plan["Heap Fetches"])}</b></span>`
            : `<span>Отсеяно фильтром <b>${num(plan["Rows Removed by Filter"] ?? 0)}</b></span>`
        }
      </div>
    </article>`,
    )
    .join("");
  const diff = before.time - after.time;
  const factor =
    Math.min(before.time, after.time) > 0
      ? num(Math.max(before.time, after.time) / Math.min(before.time, after.time), 1) + "×"
      : "—";
  const delta =
    diff === 0 ? "Медианы совпали" : diff > 0 ? "Поиск с индексом быстрее" : "Поиск с индексом медленнее";
  return (
    `<div class="grid">${cards}</div>` +
    note(
      factor,
      `${delta} · ${num(before.blocks)} → ${num(after.blocks)} обращений к буферам`,
      `<code>${esc(data.ddl)}</code><br>После сравнения стенд удалил индекс. Время его создания в замеры не входит.`,
    )
  );
}

function slow(data, rows) {
  if (!rows.length)
    return empty(
      "activity",
      "Запросов с таким порогом пока нет",
      "Создайте нагрузку или уменьшите порог и нажмите «Обновить».",
    );
  const body = rows
    .map(
      (r) => `<tr>
    <td><code>${esc(r.query)}</code><svg class="bar" width="100%" aria-hidden="true"><rect fill="currentColor" height="5" width="${rows[0].total_exec_ms ? (100 * r.total_exec_ms) / rows[0].total_exec_ms : 0}%"/></svg></td>
    <td>${num(r.calls)}</td><td>${num(r.mean_exec_ms, 3)}</td><td>${num(r.total_exec_ms, 2)}</td>
  </tr>`,
    )
    .join("");
  return (
    `<article class="table"><table><thead><tr><th>Запрос</th><th>Вызовы</th><th>Среднее, мс</th><th>Всего, мс</th></tr></thead><tbody>${body}</tbody></table></article>` +
    note(
      num(rows.length),
      "Запросы по суммарному времени",
      "pg_stat_statements объединяет похожие запросы и заменяет значения на $1, $2 и т. д. Повторите нагрузку и сравните число вызовов.",
    )
  );
}

function locks(data, report) {
  const lock = report.active_locks[0];
  if (!lock)
    return empty(
      "lock",
      "Нет ожидающих транзакций",
      "Создайте конфликт и проследите, как растёт время ожидания второго процесса.",
    );
  const wait = lock.blocked_wait_sec == null ? "—" : num(lock.blocked_wait_sec, 1) + " с";
  return (
    `<div class="grid">
    <article><h2>Держит блокировку</h2><div class="big">PID ${lock.blocking_pid}</div>
    <p>${esc(lock.blocking_user)} · ${esc(lock.blocking_state)}</p><pre>${esc(lock.blocking_query)}</pre></article>
    <article class="green"><h2>Ждёт освобождения</h2><div class="big">PID ${lock.blocked_pid}</div>
    <p>${esc(lock.blocked_user)} · заказ № ${data.lockedID}</p><pre>${esc(lock.blocked_query)}</pre></article></div>` +
    note(
      wait,
      "Время ожидания по данным PostgreSQL",
      "Проверяем раз в секунду. Снимите блокировку вручную или дождитесь автоматического отката через минуту после старта.",
    )
  );
}

function broker(data, report) {
  const stream = report.streams[0];
  const worker = stream?.consumers[0];
  if (!worker) return empty("queue", "Обработчик не найден", "Проверьте поток ORDERS и обновите данные.");
  const pending = worker.num_pending,
    inflight = worker.num_ack_pending;
  const total = stream.messages,
    done = total - pending - inflight;
  const columns = [
    ["В очереди", pending, "Ждут доставки"],
    ["У обработчика", inflight, "Ждут подтверждения"],
    ["Подтверждено", done, "Получен ACK"],
  ];
  return (
    `<div class="flow">${columns
      .map(
        ([label, count, hint], i) => `<article class="${i === 2 ? "green" : ""}">
    <h2>${label}</h2><div class="big">${num(count)}</div><p>${hint}</p>
    <svg class="bar" width="100%" aria-hidden="true"><rect fill="currentColor" height="5" width="${total ? (100 * count) / total : 0}%"/></svg></article>`,
      )
      .join("")}</div>` +
    note(
      num(total),
      `Сообщения в ${esc(stream.name)} · ${esc(worker.consumer)}`,
      "Подтверждение снимает ожидание ACK. Сообщения остаются в потоке. Число подтверждённых рассчитывается как разность общего числа и двух очередей.",
    )
  );
}

function tree(plan) {
  return `<div class="tree"><h3><b>${esc(plan["Node Type"])}</b> ${esc(plan["Relation Name"] ?? "")}</h3>
    <span class="muted">Оценка строк · ${num(plan["Plan Rows"])} &nbsp; Стоимость · ${num(plan["Total Cost"], 2)}</span>
    ${["Index Name", "Index Cond", "Filter", "Hash Cond"]
      .filter((k) => plan[k])
      .map((k) => `<code>${k} · ${esc(plan[k])}</code>`)
      .join("")}
    ${(plan.Plans ?? []).map(tree).join("")}</div>`;
}
function sql(data, result) {
  const c = data.calls[0];
  if (c.error)
    return `<article class="denied"><h2>Сервер отклонил запрос</h2><pre>${esc(c.error)}</pre><p>Проверьте синтаксис и права. Для этого инструмента нужен один поддерживаемый SELECT.</p></article>`;
  return (
    `<article><div class="row"><h2>План PostgreSQL</h2><span class="badge">analyze = false</span></div>${tree(result[0].Plan)}</article>` +
    note(
      "EXPLAIN",
      "Как прочитать план",
      "Вложенные операции передают строки родительским. Стоимость выражена в условных единицах планировщика. Время выполнения здесь не измеряется.",
    )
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

function preview() {
  text($("#op"), field("compare", "range").value === "one" ? "=" : "<=");
  text($("#client"), field("compare", "id").value || "…");
}
function example() {
  field("sql", "sql").value = examples[field("sql", "example").selectedIndex];
}

// Request only the fields used by this action. In particular, a draft batch
// size must never prevent an ACK, a refresh or a rollback.
function parameters(action) {
  const values = { action };
  if (action === "compare") {
    values.id = field("compare", "id").valueAsNumber;
    values.range = field("compare", "range").value === "many";
  }
  if (action === "sql") values.sql = field("sql", "sql").value;
  if (action === "block") values.id = field("locks", "id").valueAsNumber;
  if (["slow", "load", "clear"].includes(action)) values.minMS = field("slow", "minMS").valueAsNumber;
  if (action === "load") values.count = field("slow", "count").valueAsNumber;
  if (action === "publish" || action === "fetch") values.count = field("broker", "count").valueAsNumber;
  return values;
}

function caption() {
  const view = views.get(tab);
  const old = view?.params;
  let label = "",
    changed = false;
  if (old) {
    const draft = parameters(tab);
    if (tab === "compare") {
      changed = old.id !== draft.id || old.range !== draft.range;
      label = `ID ${old.range ? "≤" : "="} ${old.id}`;
    } else if (tab === "slow") {
      changed = old.minMS !== draft.minMS;
      label = `Порог · ${old.minMS.toLocaleString("ru-RU", { maximumFractionDigits: 12 })} мс`;
    } else if (tab === "sql") {
      changed = old.sql !== draft.sql;
      label = changed ? "Запрос изменён" : "Результат проверки";
    } else if (tab === "locks") {
      label = view.data.lockedID
        ? `Заказ № ${view.data.lockedID} · обновление раз в секунду`
        : "Состояние блокировок";
    } else label = "Состояние потока";
    if (changed || view.error) label = "Предыдущий результат · " + label;
  }
  if (pending.has(tab)) label = label ? label + " · обновляем…" : "Запрос к MCP…";
  text($("#caption"), label);
  $("#caption").classList.toggle("changed", changed || !!view?.error);
}

function controls() {
  const data = views.get(tab)?.data;
  const lock = tab === "locks" && data?.lockedID;
  const worker = tab === "broker" && data?.calls[0].result.streams[0]?.consumers[0];
  const inactive = {
    block: !!lock,
    release: !lock,
    fetch: !worker?.num_pending,
    ack: !worker?.num_ack_pending,
  };
  const busy = pending.has(tab);
  for (const btn of document.querySelectorAll("#" + tab + " button")) {
    const disabled = busy || !!inactive[btn.value];
    if (btn.disabled !== disabled) btn.disabled = disabled;
  }
  if (tab === "locks") {
    const id = field("locks", "id");
    if (id.disabled !== !!lock) id.disabled = !!lock;
    if (lock && id.valueAsNumber !== lock) id.value = lock;
  }
  if ($("#raw").disabled !== !data) $("#raw").disabled = !data;
  if (busy) output.setAttribute("aria-busy", "true");
  else if (output.hasAttribute("aria-busy")) output.removeAttribute("aria-busy");
  caption();
}

function display() {
  const view = views.get(tab);
  const data = view?.data;
  if (data) {
    const template = document.createElement("template");
    template.innerHTML = tabs[tab][3](data, data.calls[0].result);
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
  if (!poll) {
    pending.add(name);
    controls();
  }
  queue = queue
    .then(async () => {
      try {
        if (mode !== "manual" && name !== tab) return;
        const data = await request(params);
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
  const [title, desc, tool] = tabs[name];
  text($("h1"), title);
  text($("#intro p"), desc);
  text($("#tool"), tool);
  display();
  if (name === "compare" || name === "sql") {
    if (!views.has(name)) run(name, "auto");
  } else if (name !== "slow" || field("slow", "minMS").validity.valid) {
    run(name, "auto");
  }
}

function showCall() {
  $("dialog pre").textContent = JSON.stringify(dialogCalls[$("dialog select").selectedIndex], null, 2);
}
$("#raw").onclick = () => {
  dialogCalls = views.get(tab).data.calls;
  const half = dialogCalls.length / 2;
  $("dialog select").hidden = dialogCalls.length === 1;
  $("dialog select").replaceChildren(
    ...dialogCalls.map(
      (_, i) => new Option((i < half ? "Без индекса" : "С индексом") + " · " + ((i % half) + 1), i),
    ),
  );
  showCall();
  dialog.showModal();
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
    if (tab === "slow" && !field("slow", "minMS").reportValidity()) return;
    run(event.submitter?.value || tab);
  };
});
$("#compare").oninput = () => {
  preview();
  caption();
};
field("sql", "sql").oninput = caption;
field("sql", "example").onchange = () => {
  example();
  caption();
};
field("slow", "minMS").oninput = caption;
field("slow", "minMS").onkeydown = (event) => {
  if (event.key === "Enter") {
    event.preventDefault();
    $("#slow").requestSubmit($('#slow button[value="slow"]'));
  }
};
setInterval(() => {
  if (tab === "locks" && views.get(tab)?.data?.lockedID && !dialog.open && !document.hidden)
    run("locks", "poll");
}, 1000);
example();
preview();
openTab("compare");
