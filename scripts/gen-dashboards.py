#!/usr/bin/env python3
"""Генерує дашборди Grafana як JSON у k8s/dashboards/<Папка>/<файл>.json.

Принцип: 4 дашборди замість десятків типових, у логічній ієрархії.
  SRE/slo-overview        «чи все добре і чи вистачає бюджету?»  (головна сторінка)
  SRE/service-demo-api    «що саме зламалось?» RED + трейси + логи + залежності + насичення
  Platform/kubernetes     USE-метод для вузлів і подів
  Platform/otel-pipeline  чи не втрачаємо ми телеметрію (і скільки шуму відсікли)

Усі запити перевірені проти живих Prometheus/Loki/Tempo (scripts/check-dashboards.sh).
"""
import json, os, pathlib

OUT = pathlib.Path(__file__).resolve().parent.parent / "k8s" / "dashboards"
PROM = {"type": "prometheus", "uid": "prometheus"}
LOKI = {"type": "loki", "uid": "loki"}
TEMPO = {"type": "tempo", "uid": "tempo"}

SRV = 'span_kind="SPAN_KIND_SERVER",http_route!~"/healthz|/readyz"'  # як у правилах SLO: без проб


class Board:
    def __init__(self, uid, title, folder, tags, desc, variables=None, links=None):
        self.uid, self.title, self.folder, self.tags, self.desc = uid, title, folder, tags, desc
        self.vars, self.links, self.panels, self._id = variables or [], links or [], [], 0

    def nid(self):
        self._id += 1
        return self._id

    def add(self, p):
        p["id"] = self.nid()
        self.panels.append(p)

    def json(self):
        return {
            "uid": self.uid, "title": self.title, "tags": self.tags, "description": self.desc,
            "schemaVersion": 39, "version": 1, "editable": True, "graphTooltip": 1,
            "time": {"from": "now-3h", "to": "now"}, "refresh": "30s", "timezone": "browser",
            "templating": {"list": self.vars}, "panels": self.panels,
            "links": self.links + [{"type": "dashboards", "tags": ["sre"], "asDropdown": False, "title": "SRE", "icon": "bolt", "includeVars": True, "keepTime": True},
                                   {"type": "dashboards", "tags": ["platform"], "asDropdown": False, "title": "Platform", "icon": "cloud", "includeVars": True, "keepTime": True}],
            "annotations": {"list": [{"builtIn": 1, "datasource": {"type": "grafana", "uid": "-- Grafana --"}, "enable": True, "hide": True, "iconColor": "rgba(0, 211, 255, 1)", "name": "Annotations & Alerts", "type": "dashboard"},
                                     {"name": "Алерти що спрацювали", "datasource": PROM, "enable": True, "iconColor": "red", "expr": 'ALERTS{alertstate="firing",alertname=~"ErrorBudget.*|LatencySLO.*"}', "titleFormat": "{{alertname}}", "textFormat": "{{service_name}} {{k8s_namespace_name}}", "step": "30s"}]},
        }


def thr(steps):
    return {"mode": "absolute", "steps": [{"color": c, "value": v} for v, c in steps]}


def row(b, title, y):
    b.add({"type": "row", "title": title, "collapsed": False, "gridPos": {"h": 1, "w": 24, "x": 0, "y": y}, "panels": []})


def text(b, md, x, y, w, h, title=""):
    b.add({"type": "text", "title": title, "gridPos": {"h": h, "w": w, "x": x, "y": y}, "options": {"mode": "markdown", "content": md}, "transparent": True})


def stat(b, title, expr, x, y, w=4, h=4, unit="short", steps=None, desc="", legend="", decimals=None, spark=True, minv=None, maxv=None):
    fc = {"defaults": {"unit": unit, "thresholds": thr(steps or [(None, "green")]), "color": {"mode": "thresholds"}}, "overrides": []}
    if decimals is not None:
        fc["defaults"]["decimals"] = decimals
    if minv is not None:
        fc["defaults"]["min"] = minv
    if maxv is not None:
        fc["defaults"]["max"] = maxv
    b.add({"type": "stat", "title": title, "description": desc, "datasource": PROM, "gridPos": {"h": h, "w": w, "x": x, "y": y},
           "targets": [{"expr": expr, "legendFormat": legend, "refId": "A", "instant": False}], "fieldConfig": fc,
           "options": {"colorMode": "background", "graphMode": "area" if spark else "none", "textMode": "auto", "reduceOptions": {"calcs": ["lastNotNull"]}, "justifyMode": "center"}})


def ts(b, title, targets, x, y, w=12, h=8, unit="short", desc="", stack=False, minv=None, maxv=None, lines=None, fill=12, ds=PROM):
    """targets: [(expr, legend)]; lines: [(expr, legend, color)] — пунктирні порогові лінії."""
    tg = [{"expr": e, "legendFormat": l, "refId": chr(65 + i)} for i, (e, l) in enumerate(targets)]
    overrides = []
    for j, (e, l, c) in enumerate(lines or []):
        ref = chr(65 + len(tg))
        tg.append({"expr": e, "legendFormat": l, "refId": ref})
        overrides.append({"matcher": {"id": "byName", "options": l}, "properties": [
            {"id": "color", "value": {"mode": "fixed", "fixedColor": c}}, {"id": "custom.lineStyle", "value": {"fill": "dash", "dash": [10, 10]}},
            {"id": "custom.fillOpacity", "value": 0}, {"id": "custom.lineWidth", "value": 1}, {"id": "custom.showPoints", "value": "never"}]})
    d = {"unit": unit, "custom": {"lineWidth": 2, "fillOpacity": fill, "showPoints": "never", "spanNulls": True,
                                  "stacking": {"mode": "normal" if stack else "none", "group": "A"}}}
    if minv is not None:
        d["min"] = minv
    if maxv is not None:
        d["max"] = maxv
    b.add({"type": "timeseries", "title": title, "description": desc, "datasource": ds, "gridPos": {"h": h, "w": w, "x": x, "y": y},
           "targets": tg, "fieldConfig": {"defaults": d, "overrides": overrides},
           "options": {"legend": {"displayMode": "table", "placement": "bottom", "calcs": ["lastNotNull", "max"]}, "tooltip": {"mode": "multi", "sort": "desc"}}})


def table(b, title, queries, x, y, w=24, h=8, desc="", overrides=None, sort=None, join=None):
    """queries: [(expr, refId-імя колонки)] — instant-запити, злиті за labels."""
    tg = [{"expr": e, "refId": chr(65 + i), "instant": True, "format": "table"} for i, (e, _) in enumerate(queries)]
    renames = {f"Value #{chr(65 + i)}": n for i, (_, n) in enumerate(queries)}
    renames["Value"] = queries[0][1]   # один запит: поле зветься просто Value
    # після join кожна колонка-мітка дублюється з суфіксом: лишаємо лише першу
    excl = {"Time": True, "__name__": True}
    for i in range(0, 12):
        excl.update({f"__name__ {i}": True, f"service_name {i}": True, f"k8s_namespace_name {i}": True, f"http_route {i}": True, f"Time {i}": True})
    first = {"id": "joinByField", "options": {"byField": join, "mode": "outer"}} if join and len(queries) > 1 else {"id": "merge"}
    b.add({"type": "table", "title": title, "description": desc, "datasource": PROM, "gridPos": {"h": h, "w": w, "x": x, "y": y}, "targets": tg,
           "transformations": [first, {"id": "organize", "options": {"excludeByName": excl, "renameByName": renames}}],
           "fieldConfig": {"defaults": {"custom": {"cellOptions": {"type": "auto"}}}, "overrides": overrides or []},
           "options": {"showHeader": True, "sortBy": [{"displayName": sort, "desc": True}] if sort else []}})


def colorcell(col, unit, steps, minv=None, maxv=None):
    d = [{"id": "unit", "value": unit}, {"id": "custom.cellOptions", "value": {"type": "color-background", "mode": "gradient"}},
         {"id": "thresholds", "value": thr(steps)}, {"id": "color", "value": {"mode": "thresholds"}}]
    if minv is not None:
        d.append({"id": "min", "value": minv})
    if maxv is not None:
        d.append({"id": "max", "value": maxv})
    return {"matcher": {"id": "byName", "options": col}, "properties": d}


def logs(b, title, expr, x, y, w=24, h=9, desc=""):
    b.add({"type": "logs", "title": title, "description": desc, "datasource": LOKI, "gridPos": {"h": h, "w": w, "x": x, "y": y},
           "targets": [{"expr": expr, "refId": "A", "queryType": "range", "maxLines": 200}],
           "options": {"showTime": True, "wrapLogMessage": True, "enableLogDetails": True, "prettifyLogMessage": False, "sortOrder": "Descending", "dedupStrategy": "none", "enableInfiniteScrolling": False}})


def traces(b, title, q, x, y, w=12, h=9, desc=""):
    b.add({"type": "table", "title": title, "description": desc, "datasource": TEMPO, "gridPos": {"h": h, "w": w, "x": x, "y": y},
           "targets": [{"refId": "A", "queryType": "traceql", "query": q, "limit": 20, "tableType": "traces"}],
           "fieldConfig": {"defaults": {}, "overrides": [
               {"matcher": {"id": "byName", "options": "traceID"}, "properties": [{"id": "links", "value": [{"title": "Відкрити трейс", "url": "/explore?left=%7B%22datasource%22:%22tempo%22,%22queries%22:%5B%7B%22refId%22:%22A%22,%22queryType%22:%22traceql%22,%22query%22:%22${__value.raw}%22%7D%5D%7D"}]}]}]},
           "options": {"showHeader": True}})


def var_env(multi=True, default="All"):
    v = {"name": "env", "label": "Середовище", "type": "query", "datasource": PROM, "refresh": 2, "sort": 1,
         "query": {"query": 'label_values(calls_total{service_name="demo-api"}, k8s_namespace_name)', "refId": "v"},
         "includeAll": multi, "multi": multi, "allValue": "demo-.*", "current": {"text": default, "value": "$__all" if default == "All" else default}}
    return v


# ---------------------------------------------------------------- 1. SLO overview
def slo_overview():
    b = Board("slo-overview", "SLO Overview", "SRE", ["sre", "slo"],
              "Головна сторінка. Відповідає на одне питання: чи ми в межах SLO і скільки бюджету помилок лишилось.",
              [var_env()])
    E = 'k8s_namespace_name=~"$env"'
    text(b, "**Як читати.** SLO = **99.9%** успішних запитів (health-проби не рахуємо). **Error budget** = дозволені 0.1% помилок. "
            "**Burn rate** показує, у скільки разів швидше за норму ми його палимо: `1×` рівно за бюджетом, `6×` це тікет, `14.4×` це пейдж. "
            "Далі: клік на сервіс у таблиці → дашборд **Service** → трейси й логи.", 0, 0, 24, 3)
    row(b, "Стан зараз", 3)
    stat(b, "Бюджет помилок лишилось (24h)", f"slo:error_budget_remaining:ratio{{{E}}}", 0, 4, 6, 5, "percentunit",
         [(None, "red"), (0.25, "orange"), (0.5, "yellow"), (0.75, "green")], "1 = бюджет цілий, 0 = вичерпано, менше 0 = перевитрачено (SLO порушено).", "{{k8s_namespace_name}}", 1, False, None, 1)
    stat(b, "Доступність (SLI, 24h)", f"1 - slo:error_ratio:rate24h{{{E}}}", 6, 4, 6, 5, "percentunit",
         [(None, "red"), (0.995, "orange"), (0.999, "green")], "Частка успішних запитів. Зелений = вище SLO 99.9%.", "{{k8s_namespace_name}}", 3, False)
    stat(b, "Швидкість спалювання (1h)", f"slo:burn_rate:1h{{{E}}}", 12, 4, 6, 5, "none",
         [(None, "green"), (1, "yellow"), (6, "orange"), (14.4, "red")], "Множник до норми. Жовтий >1, помаранчевий >6 (тікет), червоний >14.4 (пейдж).", "{{k8s_namespace_name}}", 2, False)
    stat(b, "Алерти, що горять", 'count(ALERTS{alertstate="firing",alertname=~"ErrorBudget.*|LatencySLO.*|Otel.*"}) or vector(0)', 18, 4, 3, 5, "none",
         [(None, "green"), (1, "red")], "Бюджетні й OTel-алерти.", "", 0, False)
    stat(b, "Запитів/с", f"sum(slo:requests:rate5m{{{E}}})", 21, 4, 3, 5, "reqps", None, "Користувацький трафік без health-проб.", "", 2)
    row(b, "Сервіси за середовищами", 9)
    table(b, "Рівень сервісу",
          [(f"slo:requests:rate5m{{{E}}}", "RPS"), (f"1 - slo:error_ratio:rate24h{{{E}}}", "Доступність 24h"),
           (f"slo:error_budget_remaining:ratio{{{E}}}", "Бюджет"), (f"slo:burn_rate:1h{{{E}}}", "Burn 1h"), (f"slo:burn_rate:6h{{{E}}}", "Burn 6h"),
           (f"slo:latency_sli:ratio1h{{{E}}}", "Швидше 500мс (1h)")], 0, 10, 24, 6,
          "Один рядок на сервіс і середовище. Колір = чи ми в межах SLO.",
          [colorcell("Доступність 24h", "percentunit", [(None, "red"), (0.995, "orange"), (0.999, "green")]),
           colorcell("Бюджет", "percentunit", [(None, "red"), (0.25, "orange"), (0.5, "yellow"), (0.75, "green")]),
           colorcell("Burn 1h", "none", [(None, "green"), (1, "yellow"), (6, "orange"), (14.4, "red")]),
           colorcell("Burn 6h", "none", [(None, "green"), (1, "yellow"), (6, "orange"), (14.4, "red")]),
           colorcell("Швидше 500мс (1h)", "percentunit", [(None, "red"), (0.99, "green")]),
           {"matcher": {"id": "byName", "options": "RPS"}, "properties": [{"id": "unit", "value": "reqps"}, {"id": "decimals", "value": 2}]},
           {"matcher": {"id": "byName", "options": "service_name"}, "properties": [{"id": "displayName", "value": "Сервіс"}, {"id": "links", "value": [{"title": "Відкрити сервіс", "url": "/d/service-demo-api?var-env=${__data.fields.k8s_namespace_name}&${__url_time_range}"}]}]},
           {"matcher": {"id": "byName", "options": "k8s_namespace_name"}, "properties": [{"id": "displayName", "value": "Середовище"}]}], "Бюджет", join="k8s_namespace_name")
    row(b, "Динаміка", 16)
    ts(b, "Burn rate: коли б спрацювали алерти", [(f"slo:burn_rate:1h{{{E}}}", "1h {{k8s_namespace_name}}"), (f"slo:burn_rate:6h{{{E}}}", "6h {{k8s_namespace_name}}")], 0, 17, 12, 8, "none",
       "Алерт Fast: 1h > 14.4 і 5m > 14.4. Slow: 6h > 6 і 30m > 6. Лінії це пороги.", lines=[("vector(14.4)", "поріг пейджа", "red"), ("vector(6)", "поріг тікета", "orange")], minv=0)
    ts(b, "Бюджет помилок лишилось", [(f"slo:error_budget_remaining:ratio{{{E}}}", "{{k8s_namespace_name}}")], 12, 17, 12, 8, "percentunit",
       "Кожна помилка зменшує бюджет. Пряма вниз = ми палимо бюджет.", lines=[("vector(0)", "вичерпано", "red")], fill=8)
    ts(b, "Доступність проти SLO", [(f"1 - slo:error_ratio:rate5m{{{E}}}", "{{k8s_namespace_name}} 5m")], 0, 25, 12, 8, "percentunit",
       "SLI за 5 хв. Нижче лінії SLO = ми порушуємо ціль у цю мить.", lines=[("slo:objective:ratio", "SLO", "green")], minv=0.98, maxv=1)
    ts(b, "Латентність: частка запитів швидше 500 мс", [(f"slo:latency_sli:ratio5m{{{E}}}", "{{k8s_namespace_name}}")], 12, 25, 12, 8, "percentunit",
       "Ціль 99%. Ліміт 500 мс.", lines=[("vector(0.99)", "ціль 99%", "green")], minv=0.9, maxv=1)
    return b


# ---------------------------------------------------------------- 2. Service demo-api
def service_dashboard():
    envvar = var_env(multi=False, default="demo-stage")
    routev = {"name": "route", "label": "Маршрут", "type": "query", "datasource": PROM, "refresh": 2, "sort": 1, "includeAll": True, "allValue": ".+",
              "multi": False, "current": {"text": "All", "value": "$__all"},
              "query": {"query": 'label_values(calls_total{service_name="demo-api",span_kind="SPAN_KIND_SERVER",http_route!~"/healthz|/readyz"}, http_route)', "refId": "r"}}
    b = Board("service-demo-api", "Service: demo-api", "SRE", ["sre", "service"],
              "RED-метод (Rate, Errors, Duration) + трейси + логи + залежності + насичення одного сервісу.", [envvar, routev])
    S = f'service_name="demo-api",{SRV},k8s_namespace_name="$env",http_route=~"$route"'
    text(b, "Дивись зверху вниз: **чи погано** (RED) → **де саме** (маршрути) → **який запит** (трейси) → **чому** (логи) → **від чого залежить** (БД) → **чи не тісно** (ресурси). "
            "Змінні зверху: середовище й маршрут.", 0, 0, 24, 2)
    row(b, "Золоті сигнали (RED)", 2)
    stat(b, "Запитів/с", f"sum(rate(calls_total{{{S}}}[5m]))", 0, 3, 4, 4, "reqps", None, "Rate.", "", 2)
    stat(b, "Помилки %", f'100 * (sum(rate(calls_total{{{S},status_code="STATUS_CODE_ERROR"}}[5m])) or vector(0)) / sum(rate(calls_total{{{S}}}[5m]))', 4, 3, 4, 4, "percent",
         [(None, "green"), (0.1, "yellow"), (1, "orange"), (5, "red")], "Errors. SLO допускає 0.1%.", "", 2)
    stat(b, "Затримка p95", f"histogram_quantile(0.95, sum by (le) (rate(duration_milliseconds_bucket{{{S}}}[5m])))", 8, 3, 4, 4, "ms",
         [(None, "green"), (250, "yellow"), (500, "red")], "Duration. Ліміт SLO 500 мс.", "", 0)
    stat(b, "Доступність 24h", f'1 - slo:error_ratio:rate24h{{service_name="demo-api",k8s_namespace_name="$env"}}', 12, 3, 4, 4, "percentunit",
         [(None, "red"), (0.995, "orange"), (0.999, "green")], "SLI за 24 години (усі маршрути).", "", 3, False)
    stat(b, "Бюджет лишилось", f'slo:error_budget_remaining:ratio{{service_name="demo-api",k8s_namespace_name="$env"}}', 16, 3, 4, 4, "percentunit",
         [(None, "red"), (0.25, "orange"), (0.5, "yellow"), (0.75, "green")], "Error budget за 24h.", "", 1, False, None, 1)
    stat(b, "Burn 1h", f'slo:burn_rate:1h{{service_name="demo-api",k8s_namespace_name="$env"}}', 20, 3, 4, 4, "none",
         [(None, "green"), (1, "yellow"), (6, "orange"), (14.4, "red")], "Множник до норми.", "", 2, False)
    ts(b, "Трафік за статусом", [(f"sum by (http_status_code) (rate(calls_total{{{S}}}[5m]))", "{{http_status_code}}")], 0, 7, 8, 8, "reqps", "Стек за HTTP-статусом.", stack=True)
    ts(b, "Затримка p50 / p95 / p99", [(f"histogram_quantile({q}, sum by (le) (rate(duration_milliseconds_bucket{{{S}}}[5m])))", f"p{int(q*100)}") for q in (0.5, 0.95, 0.99)],
       8, 7, 8, 8, "ms", "Перцентилі з гістограми spanmetrics (рахуються зі ВСІХ трейсів, не лише збережених).", lines=[("vector(500)", "SLO 500мс", "red")], minv=0)
    ts(b, "Частка помилок", [(f'100 * (sum(rate(calls_total{{{S},status_code="STATUS_CODE_ERROR"}}[5m])) or vector(0)) / sum(rate(calls_total{{{S}}}[5m]))', "помилки %")],
       16, 7, 8, 8, "percent", "Лінія = бюджет SLO (0.1%).", lines=[("vector(0.1)", "бюджет 0.1%", "orange")], minv=0)
    row(b, "Де саме: маршрути", 15)
    table(b, "RED по маршрутах", [
        (f"sum by (http_route) (rate(calls_total{{{S}}}[5m]))", "RPS"),
        (f'100 * (sum by (http_route) (rate(calls_total{{{S},status_code="STATUS_CODE_ERROR"}}[5m])) or (0 * sum by (http_route) (rate(calls_total{{{S}}}[5m])))) / sum by (http_route) (rate(calls_total{{{S}}}[5m]))', "Помилки %"),
        (f"histogram_quantile(0.95, sum by (http_route, le) (rate(duration_milliseconds_bucket{{{S}}}[5m])))", "p95 мс")], 0, 16, 24, 6,
        "Кожен маршрут окремо. Сортуй за помилками чи затримкою.",
        [colorcell("Помилки %", "percent", [(None, "green"), (0.1, "yellow"), (1, "orange"), (5, "red")]),
         colorcell("p95 мс", "ms", [(None, "green"), (250, "yellow"), (500, "red")]),
         {"matcher": {"id": "byName", "options": "RPS"}, "properties": [{"id": "unit", "value": "reqps"}, {"id": "decimals", "value": 2}]},
         {"matcher": {"id": "byName", "options": "http_route"}, "properties": [{"id": "displayName", "value": "Маршрут"}]}], "Помилки %", join="http_route")
    row(b, "Який запит: трейси (Tempo)", 22)
    ns = '$env'
    traces(b, "Трейси з помилками", f'{{ resource.service.name = "demo-api" && resource.k8s.namespace.name = "{ns}" && status = error }}', 0, 23, 12, 9,
           "Клік на traceID відкриває трейс: видно, який спан зламався й де пішов час.")
    traces(b, "Найповільніші трейси", f'{{ resource.service.name = "demo-api" && resource.k8s.namespace.name = "{ns}" && span.http.route != "/healthz" && span.http.route != "/readyz" && kind = server }} | select(span.http.route)', 12, 23, 12, 9,
           "Серверні спани без проб. Сортуй за тривалістю.")
    row(b, "Чому: логи (Loki)", 32)
    logs(b, "Помилки й попередження", f'{{k8s_namespace_name="$env", k8s_container_name="api"}} |~ "(?i)(error|warn|exception|traceback)"', 0, 33, 24, 8,
         "Тільки проблемні рядки. У кожному є trace_id=…: клік на нього відкриває трейс.")
    logs(b, "Усі логи сервісу (без проб)", f'{{k8s_namespace_name="$env", k8s_container_name="api"}} !~ "(GET|HEAD) /(healthz|readyz|metrics)"', 0, 41, 24, 8,
         "Проби відсікає OTel-агент ще до сховища, тут додатковий фільтр про всяк випадок.")
    row(b, "Від чого залежить: база даних", 49)
    ts(b, "Затримка запитів до Postgres p95", [(f'histogram_quantile(0.95, sum by (le) (rate(duration_milliseconds_bucket{{service_name="demo-api",span_kind="SPAN_KIND_CLIENT",k8s_namespace_name="$env"}}[5m])))', "p95 БД")],
       0, 50, 12, 7, "ms", "Клієнтські спани сервісу (SQL). Якщо росте разом із затримкою API, винна база.", minv=0)
    ts(b, "Запити до БД/с", [('sum by (span_name) (rate(calls_total{service_name="demo-api",span_kind="SPAN_KIND_CLIENT",k8s_namespace_name="$env"}[5m]))', "{{span_name}}")],
       12, 50, 12, 7, "reqps", "Які SQL-операції виконує сервіс.")
    row(b, "Чи не тісно: насичення (USE)", 57)
    ts(b, "CPU подів проти запиту", [('sum by (pod) (rate(container_cpu_usage_seconds_total{namespace="$env",container="api"}[2m]))', "{{pod}}")], 0, 58, 8, 7, "cores",
       "Використання CPU.", lines=[('sum(kube_pod_container_resource_requests{namespace="$env",container="api",resource="cpu"}) / count(kube_pod_container_resource_requests{namespace="$env",container="api",resource="cpu"})', "запит", "orange")])
    ts(b, "Пам'ять подів проти ліміту", [('sum by (pod) (container_memory_working_set_bytes{namespace="$env",container="api"})', "{{pod}}")], 8, 58, 8, 7, "bytes",
       "Working set. Наближення до ліміту = ризик OOMKill.", lines=[('max(kube_pod_container_resource_limits{namespace="$env",container="api",resource="memory"})', "ліміт", "red")])
    ts(b, "Рестарти й репліки", [('sum(kube_pod_container_status_restarts_total{namespace="$env",container="api"})', "рестарти (сума)"),
                                 ('sum(kube_pod_container_status_ready{namespace="$env",container="api"})', "готові репліки")], 16, 58, 8, 7, "short",
       "Стрибок рестартів = падіння або OOM.")
    return b


# ---------------------------------------------------------------- 3. Kubernetes (USE)
def k8s_dashboard():
    b = Board("kubernetes", "Kubernetes: вузли й поди", "Platform", ["platform", "kubernetes"],
              "USE-метод (Utilization, Saturation, Errors) для вузлів, подів і сховища.",
              [{"name": "ns", "label": "Namespace", "type": "query", "datasource": PROM, "refresh": 2, "sort": 1, "includeAll": True, "multi": True, "allValue": ".*",
                "current": {"text": "All", "value": "$__all"}, "query": {"query": "label_values(kube_pod_info, namespace)", "refId": "n"}}])
    text(b, "Інфраструктурний рівень: заходь сюди, коли SLO-дашборд показав проблему, а причина не в коді. "
            "**Utilization** це скільки зайнято, **Saturation** це черги й очікування, **Errors** це рестарти й OOM.", 0, 0, 24, 2)
    row(b, "Вузли", 2)
    stat(b, "Вузлів Ready", 'sum(kube_node_status_condition{condition="Ready",status="true"})', 0, 3, 4, 4, "none", [(None, "red"), (2, "green")], "", "", 0, False)
    stat(b, "CPU кластера", '1 - avg(rate(node_cpu_seconds_total{mode="idle"}[5m]))', 4, 3, 4, 4, "percentunit", [(None, "green"), (0.7, "yellow"), (0.9, "red")], "Середнє по вузлах.", "", 0, False, 0, 1)
    stat(b, "Пам'ять кластера", '1 - sum(node_memory_MemAvailable_bytes) / sum(node_memory_MemTotal_bytes)', 8, 3, 4, 4, "percentunit", [(None, "green"), (0.75, "yellow"), (0.9, "red")], "", "", 0, False, 0, 1)
    stat(b, "Подів Pending", 'sum(kube_pod_status_phase{phase="Pending"}) or vector(0)', 12, 3, 4, 4, "none", [(None, "green"), (1, "orange")], "Pending = не вистачає ресурсів або taints.", "", 0, False)
    stat(b, "OOMKilled (1h)", 'sum(increase(kube_pod_container_status_restarts_total[1h]) and on(namespace,pod,container) kube_pod_container_status_last_terminated_reason{reason="OOMKilled"}) or vector(0)', 16, 3, 4, 4, "none", [(None, "green"), (1, "red")], "Контейнери, вбиті за пам'ять.", "", 0, False)
    stat(b, "Запити CPU / місткість", 'sum(kube_pod_container_resource_requests{resource="cpu"}) / sum(kube_node_status_allocatable{resource="cpu"})', 20, 3, 4, 4, "percentunit", [(None, "green"), (0.8, "yellow"), (0.95, "red")], "Скільки CPU «заброньовано» подами. Біля 100% новий под не влізе.", "", 0, False, 0, 1.2)
    ts(b, "CPU вузлів", [('1 - avg by (instance) (rate(node_cpu_seconds_total{mode="idle"}[2m]))', "{{instance}}")], 0, 7, 8, 7, "percentunit", "", minv=0, maxv=1)
    ts(b, "Пам'ять вузлів", [('1 - node_memory_MemAvailable_bytes / node_memory_MemTotal_bytes', "{{instance}}")], 8, 7, 8, 7, "percentunit", "", minv=0, maxv=1)
    ts(b, "Диск вузлів", [('1 - node_filesystem_avail_bytes{mountpoint="/",fstype!="tmpfs"} / node_filesystem_size_bytes{mountpoint="/",fstype!="tmpfs"}', "{{instance}}")], 16, 7, 8, 7, "percentunit", "Заповнення кореня.", minv=0, maxv=1)
    row(b, "Поди й навантаження", 14)
    ts(b, "CPU за namespace", [('sum by (namespace) (rate(container_cpu_usage_seconds_total{container!="",namespace=~"$ns"}[2m]))', "{{namespace}}")], 0, 15, 12, 8, "cores", "Хто їсть CPU.", stack=True)
    ts(b, "Пам'ять за namespace", [('sum by (namespace) (container_memory_working_set_bytes{container!="",namespace=~"$ns"})', "{{namespace}}")], 12, 15, 12, 8, "bytes", "Хто їсть пам'ять.", stack=True)
    table(b, "Рестарти контейнерів (1h). Порожньо = усе стабільно", [('topk(10, sum by (namespace,pod,container) (increase(kube_pod_container_status_restarts_total{namespace=~"$ns"}[1h])) > 0)', "Рестарти")],
          0, 23, 12, 7, "Якщо порожньо, усе стабільно.", [colorcell("Рестарти", "none", [(None, "yellow"), (3, "red")])], "Рестарти")
    table(b, "Використання PVC", [('max by (namespace, persistentvolumeclaim) (kubelet_volume_stats_used_bytes / kubelet_volume_stats_capacity_bytes)', "Заповнено")],
          12, 23, 12, 7, "Заповнений диск Loki/Prometheus/черги OTel = втрата даних.", [colorcell("Заповнено", "percentunit", [(None, "green"), (0.7, "yellow"), (0.9, "red")], 0, 1)], "Заповнено")
    return b


# ---------------------------------------------------------------- 4. OTel pipeline
def otel_dashboard():
    b = Board("otel-pipeline", "Telemetry pipeline (OpenTelemetry)", "Platform", ["platform", "otel"],
              "Здоров'я самого конвеєра спостережуваності: чи не втрачаємо дані, чи не переповнена черга, скільки шуму відсікли.")
    text(b, "Спостережуваність теж може зламатись. Тут видно, чи доходять дані: **прийнято → відправлено**, **відхилено/збої** (мають бути нулі), "
            "**черга** (до 80%), і **скільки логів відсікає фільтр шуму** (проби, платформа без помилок).", 0, 0, 24, 2)
    row(b, "Втрати", 2)
    stat(b, "Відхилено (refused)", '(sum(rate(otelcol_receiver_refused_spans[5m])) + sum(rate(otelcol_receiver_refused_metric_points[5m])) + sum(rate(otelcol_receiver_refused_log_records[5m]))) or vector(0)', 0, 3, 6, 4, "ops", [(None, "green"), (0.001, "red")], "Має бути 0. Інакше memory_limiter відкидає дані.", "", 2, False)
    stat(b, "Збої експорту", '(sum(rate(otelcol_exporter_send_failed_spans[5m])) + sum(rate(otelcol_exporter_send_failed_metric_points[5m])) + sum(rate(otelcol_exporter_send_failed_log_records[5m]))) or vector(0)', 6, 3, 6, 4, "ops", [(None, "green"), (0.001, "red")], "Має бути 0. Інакше бекенд (Tempo/Loki/Prometheus) недоступний.", "", 2, False)
    stat(b, "Макс. заповнення черги", 'max(otelcol_exporter_queue_size / otelcol_exporter_queue_capacity)', 12, 3, 6, 4, "percentunit", [(None, "green"), (0.5, "yellow"), (0.8, "red")], "Черга на диску gateway. Біля 100% = дані скоро почнуть губитись.", "", 0, False, 0, 1)
    stat(b, "Логів відсічено фільтром", '1 - sum(rate(otelcol_processor_outgoing_items{processor="filter/noise"}[10m])) / sum(rate(otelcol_processor_incoming_items{processor="filter/noise"}[10m]))', 18, 3, 6, 4, "percentunit", [(None, "blue")], "Частка логів, яку фільтр не пустив у сховище (проби й платформний шум).", "", 0, False, 0, 1)
    row(b, "Потік даних", 7)
    ts(b, "Прийнято за сигналами", [('sum(rate(otelcol_receiver_accepted_spans[2m]))', "трейси (спани/с)"), ('sum(rate(otelcol_receiver_accepted_metric_points[2m]))', "метрики (точки/с)"), ('sum(rate(otelcol_receiver_accepted_log_records[2m]))', "логи (записи/с)")], 0, 8, 12, 8, "ops", "Скільки даних входить у конвеєр.")
    ts(b, "Відправлено в бекенди (gateway)", [('sum(rate(otelcol_exporter_sent_spans{exporter="otlp/tempo"}[2m]))', "трейси → Tempo"), ('sum(rate(otelcol_exporter_sent_log_records{exporter="otlphttp/loki"}[2m]))', "логи → Loki"), ('sum(rate(otelcol_exporter_sent_metric_points{exporter="prometheusremotewrite"}[2m]))', "метрики → Prometheus")], 12, 8, 12, 8, "ops",
       "Різниця між «прийнято» й «відправлено» для трейсів це tail sampling: лишаються всі помилки, повільні й 10% решти.")
    ts(b, "Фільтр шуму логів: було → стало", [('sum(rate(otelcol_processor_incoming_items{processor="filter/noise"}[2m]))', "до фільтра"), ('sum(rate(otelcol_processor_outgoing_items{processor="filter/noise"}[2m]))', "після фільтра")], 0, 16, 12, 8, "ops",
       "Різниця = шум, який не потрапив у Loki.")
    ts(b, "Заповнення черг", [('otelcol_exporter_queue_size / otelcol_exporter_queue_capacity', "{{exporter}} {{pod}}")], 12, 16, 12, 8, "percentunit", "Чим ближче до 1, тим ближче втрата даних.", minv=0, maxv=1)
    row(b, "Ресурси колекторів", 24)
    ts(b, "Пам'ять колекторів (RSS)", [('otelcol_process_memory_rss', "{{pod}}")], 0, 25, 12, 7, "bytes", "Ліміти: агент 512Mi, gateway 768Mi. Біля 80% ліміту спрацьовує memory_limiter і дані почнуть відхилятись.", fill=0)
    ts(b, "CPU колекторів", [('rate(otelcol_process_cpu_seconds[2m])', "{{pod}}")], 12, 25, 12, 7, "cores", "", fill=0)
    return b


def main():
    for b in (slo_overview(), service_dashboard(), k8s_dashboard(), otel_dashboard()):
        d = OUT / b.folder
        d.mkdir(parents=True, exist_ok=True)
        (d / f"{b.uid}.json").write_text(json.dumps(b.json(), ensure_ascii=False, indent=1))
        print("OK", b.folder, b.uid, len(b.panels), "панелей")


if __name__ == "__main__":
    main()
