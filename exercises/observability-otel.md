# Спостережуваність і OTel: вправи

Передумова: шар 4 піднятий (`scripts/obs.sh`), demo-api крутиться, Grafana через port-forward.

## 1. Burn-rate: коли спрацює алерт
- Зламати: `kubectl -n demo-prod set env rollout/demo-api ERROR_RATE=0.05` (5% помилок при бюджеті 0.1%).
- Очікуємо: `DemoApiErrorBudgetFastBurn` після ~2 хв і заповненого вікна 5 хв. Slow-алерт пізніше.
- Виміряти: час від зміни до `FIRING` в Alertmanager; порівняти з розрахунком 14.4 × 0.001.
- Пояснити: чому два вікна (довге ловить масштаб, коротке підтверджує, що це ще триває); чому алерт на симптом, а не на CPU.

## 2. Вбити gateway
- Зламати: `kubectl -n observability delete pod otel-gateway-collector-0`, під навантаженням.
- Очікуємо: агенти тримають чергу в пам'яті 120с, потім гублять. Черга gateway на PVC пережила рестарт.
- Виміряти: `otelcol_exporter_queue_size`, `otelcol_exporter_send_failed_*`, діра в Tempo за часом рестарту.
- Пояснити: різниця memory queue і persistent queue; що буде, якщо gateway лежить довше за `max_elapsed_time`.

## 3. Перевантажити колектор
- Зламати: навантаження 500 rps на `/items`, знизити `limits.memory` gateway до 256Mi.
- Очікуємо: `memory_limiter` відмовляє, `otelcol_receiver_refused_spans_total` росте.
- Пояснити: refused vs dropped; де рятує backpressure від агента; чому memory_limiter першим у pipeline.

## 4. Вибух cardinality
- Зламати: додати в код атрибут з user_id у `spanmetrics dimensions` і слати різні значення.
- Очікуємо: ріст рядів у Prometheus (`prometheus_tsdb_head_series`).
- Виправити: прибрати dimension або відсікти атрибут processor-ом `transform` на gateway.
- Пояснити: чому cardinality б'є по пам'яті Prometheus, а не по диску.

## 5. Зламана пропагація trace context
- Зламати: прибрати `tracecontext` з `propagators` в Instrumentation для одного сервісу.
- Очікуємо: трейс розривається на два корені.
- Пояснити: traceparent, baggage, де губиться контекст (черги, async, проксі).

## 6. Tail sampling губить потрібний трейс
- Зламати: `decision_wait: 1s` і сервіс, що відповідає за 3с.
- Очікуємо: рішення приймається до приходу всіх спанів, помилковий трейс не зберігається.
- Пояснити: чому tail sampling потребує всіх спанів трейса в одній репліці й що це означає для масштабування gateway.

## 7. Витік секрету в логах
- Зламати: залогувати `password=hunter2` і токен 40+ символів з demo-api.
- Очікуємо: у Loki значення замасковане правилами `redaction`.
- Пояснити: чому маскувати треба на gateway, а не в додатку; чого regex не зловить.
