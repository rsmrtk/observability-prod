"""Демо-API для стенда: HTTP + Postgres, з керованими відмовами для вправ.

Інструментація йде через OpenTelemetry Operator (auto-instrumentation Python),
а одна ручна спана показує, як додавати власні атрибути.
"""
import logging
import os
import random
import time

import psycopg
from fastapi import FastAPI, HTTPException
from opentelemetry import trace

app = FastAPI(title="demo-api")
tracer = trace.get_tracer("demo-api")
log = logging.getLogger("demo-api")
logging.basicConfig(
    level=logging.INFO,
    format='{"level":"%(levelname)s","msg":"%(message)s","trace_id":"%(otelTraceID)s","span_id":"%(otelSpanID)s"}',
)

DSN = os.environ.get("DATABASE_URL", "")
ERROR_RATE = float(os.environ.get("ERROR_RATE", "0"))   # частка 500-х, вправи SLO
LATENCY_MS = int(os.environ.get("LATENCY_MS", "0"))     # штучна затримка


def db():
    return psycopg.connect(DSN, connect_timeout=3)


@app.get("/healthz")
def healthz():
    return {"ok": True}


@app.get("/readyz")
def readyz():
    try:
        with db() as c, c.cursor() as cur:
            cur.execute("select 1")
        return {"ready": True}
    except Exception as e:  # noqa: BLE001
        raise HTTPException(503, f"db: {e}")


@app.get("/items")
def items():
    if LATENCY_MS:
        time.sleep(LATENCY_MS / 1000)
    if random.random() < ERROR_RATE:
        log.error("injected failure")
        raise HTTPException(500, "injected failure")
    with tracer.start_as_current_span("load-items") as span:
        with db() as c, c.cursor() as cur:
            cur.execute("select id, name from items order by id limit 50")
            rows = cur.fetchall()
        span.set_attribute("items.count", len(rows))
    log.info("items served count=%d", len(rows))
    return [{"id": r[0], "name": r[1]} for r in rows]


@app.post("/items/{name}")
def add(name: str):
    with db() as c, c.cursor() as cur:
        cur.execute("insert into items(name) values (%s) returning id", (name,))
        new_id = cur.fetchone()[0]
    return {"id": new_id, "name": name}
