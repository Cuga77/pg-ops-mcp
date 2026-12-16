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

function matrix(n, max) {
  const size = 200;
  const lit = max ? Math.ceil((size * n) / max) : 0;
  let cells = "";
  for (let i = 0; i < size; i++) {
    cells += `<rect x="${(i % 50) * 10}" y="${Math.floor(i / 50) * 10}" width="7.5" height="7.5" rx="1.6" fill="${i < lit ? "currentColor" : "#343844"}"/>`;
  }
  return `<svg class="matrix" viewBox="0 0 500 38"><title>Одна ячейка ≈ ${num(max / size, 1)} обращений. Округление вверх.</title>${cells}</svg>`;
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
      ${matrix(blocks, max)}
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
    <td><code>${esc(r.query)}</code><svg class="bar" width="100%" aria-hidden="true"><rect fill="currentColor" height="5" width="${(100 * r.total_exec_ms) / rows[0].total_exec_ms}%"/></svg></td>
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
  const stream = report.streams[0],
    worker = stream.consumers[0];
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

let tab,
  last,
  busy = false;
const dialog = $("dialog"),
  output = $("#result"),
  statusEl = $("#status");
const field = (form, name) => $("#" + form).elements.namedItem(name);
function preview() {
  const id = field("compare", "id").value;
  const op = field("compare", "range").value === "one" ? "=" : "&lt;=";
  $(".query").innerHTML =
    `<b>SELECT</b> id, amount_cents <b>FROM</b> orders<br><b>WHERE</b> user_id ${op} <em>${esc(id)}</em>`;
}
function example() {
  field("sql", "sql").value = examples[field("sql", "example").selectedIndex];
}
function controls() {
  const lock = tab === "locks" && last?.lockedID;
  const worker = tab === "broker" && last?.calls[0].result.streams[0].consumers[0];
  const inactive = {
    block: !!lock,
    release: !lock,
    fetch: !worker?.num_pending,
    ack: !worker?.num_ack_pending,
  };
  document.querySelectorAll("form button,nav button").forEach((btn) => {
    btn.disabled = busy || !!inactive[btn.value];
  });
  document.querySelectorAll("input,select:not(dialog select),textarea").forEach((el) => {
    el.disabled = busy || (!!lock && el === field("locks", "id"));
  });
  $("#raw").disabled = busy || !last;
}
function invalidate() {
  last = null;
  output.replaceChildren();
  $("#updated").textContent = "";
  $("#error").hidden = true;
  controls();
}

async function run(action, poll = false) {
  if (busy) return;
  const params = Object.fromEntries(new FormData($("#" + tab)));
  if (tab === "locks" && last?.lockedID) params.id = last.lockedID;
  delete params.example;
  for (const key of ["id", "minMS", "count"]) if (key in params) params[key] = Number(params[key]);
  if ("range" in params) params.range = params.range === "many";
  if (!poll) invalidate();
  busy = true;
  if (!poll) {
    output.setAttribute("aria-busy", "true");
    statusEl.textContent = "Запрос к MCP…";
  }
  controls();
  try {
    if (location.protocol === "file:")
      throw new Error("Запустите make demo и откройте http://127.0.0.1:8787 в браузере.");
    const response = await fetch("/api/run", {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ action, ...params }),
      signal: AbortSignal.timeout(20000),
    });
    if (!response.ok) throw new Error(await response.text());
    const raw = await response.text();
    // PostgreSQL query IDs may exceed the safe integer range of JavaScript.
    const data = JSON.parse(raw, (key, value, ctx) =>
      key === "query_id" && ctx?.source ? ctx.source : value,
    );
    const first = data.calls[0];
    output.innerHTML = tabs[tab][3](data, first.result);
    last = data;
    if (data.lockedID) field("locks", "id").value = data.lockedID;
    statusEl.textContent = "MCP подключён";
    statusEl.className = "live";
    $("#error").hidden = true;
    $("#source").textContent =
      tab === "broker"
        ? "NATS JetStream · observer"
        : `PostgreSQL ${data.version} · ${num(data.rows)} заказов · ops_reader`;
    $("#updated").textContent = "Обновлено в " + new Date().toLocaleTimeString("ru-RU");
  } catch (error) {
    invalidate();
    $("#error").hidden = false;
    $("#error").textContent =
      error instanceof TypeError
        ? "Нет ответа от стенда. Проверьте, что make demo запущен, и повторите запрос."
        : error.message;
    statusEl.textContent = "Ошибка запроса";
    statusEl.className = "";
    console.error(error);
  } finally {
    busy = false;
    output.removeAttribute("aria-busy");
    controls();
  }
}

function openTab(name) {
  if (busy) return;
  tab = name;
  document.querySelectorAll("form").forEach((el) => (el.hidden = el.getAttribute("id") !== name));
  document
    .querySelectorAll("nav button")
    .forEach((el) =>
      el.dataset.tab === name ? el.setAttribute("aria-current", "page") : el.removeAttribute("aria-current"),
    );
  const [title, desc, tool] = tabs[name];
  $("h1").textContent = title;
  $("#intro p").textContent = desc;
  $("#tool").textContent = tool;
  $("#source").textContent = "";
  invalidate();
  if (tab !== "sql" || field("sql", "sql").value === examples[0]) run(name);
}
function showCall() {
  $("dialog pre").textContent = JSON.stringify(last.calls[$("dialog select").selectedIndex], null, 2);
}
$("#raw").onclick = () => {
  const half = last.calls.length / 2;
  $("dialog select").hidden = last.calls.length === 1;
  $("dialog select").replaceChildren(
    ...last.calls.map(
      (c, i) => new Option((i < half ? "Без индекса" : "С индексом") + " · " + ((i % half) + 1), i),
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
    run(event.submitter?.value || tab);
  };
});
$("#compare").oninput = () => {
  preview();
  invalidate();
};
$("#sql").oninput = invalidate;
field("sql", "example").onchange = example;
field("slow", "minMS").oninput = invalidate;
setInterval(() => {
  if (tab === "locks" && last?.lockedID && !dialog.open && !document.hidden) run("locks", true);
}, 1000);
example();
preview();
openTab("compare");
