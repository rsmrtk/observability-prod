#!/usr/bin/env python3
"""Виконує КОЖЕН запит з k8s/dashboards проти живих Prometheus, Loki і Tempo.
Порожня відповідь або помилка = панель на дашборді буде порожньою. Нічого не вгадує.

Потрібні port-forward: Prometheus :19091, Loki :13101, Tempo :13201 (скрипт піднімає сам).
Запуск: python3 scripts/check-dashboards.py
"""
import glob, json, re, subprocess, sys, time, urllib.parse, urllib.request

PROM, LOKI, TEMPO = "localhost:19091", "localhost:13101", "localhost:13201"
VARS = {"$env": "demo-stage", "${env}": "demo-stage", "$route": ".*", "$ns": ".*", "$__rate_interval": "2m", "$__interval": "1m"}


def sub(s):
    for k, v in VARS.items():
        s = s.replace(k, v)
    return s


def get(url):
    with urllib.request.urlopen(url, timeout=25) as r:
        return json.load(r)


def prom(q):
    r = get(f"http://{PROM}/api/v1/query?" + urllib.parse.urlencode({"query": q}))
    return r["status"], len(r["data"]["result"])


def loki(q):
    now = int(time.time())
    r = get(f"http://{LOKI}/loki/api/v1/query_range?" + urllib.parse.urlencode({"query": q, "start": (now - 3 * 3600) * 10**9, "end": now * 10**9, "limit": 5}))
    return r["status"], sum(len(s["values"]) for s in r["data"]["result"])


def tempo(q):
    r = get(f"http://{TEMPO}/api/search?" + urllib.parse.urlencode({"q": q, "limit": 5, "start": int(time.time()) - 3 * 3600, "end": int(time.time())}))
    return "success", len(r.get("traces", []))


def main():
    pfs = []
    for port, svc, remote in ((19091, "kps-prometheus", 9090), (13101, "loki", 3100), (13201, "tempo", 3200)):
        pfs.append(subprocess.Popen(["kubectl", "-n", "observability", "port-forward", f"svc/{svc}", f"{port}:{remote}"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL))
    time.sleep(4)
    bad = total = 0
    try:
        for f in sorted(glob.glob("k8s/dashboards/*/*.json")):
            d = json.load(open(f))
            for p in d["panels"]:
                for t in p.get("targets", []):
                    ds = p.get("datasource", {}).get("type")
                    q = t.get("expr") or t.get("query")
                    if not q:
                        continue
                    q = sub(q)
                    total += 1
                    try:
                        st, n = {"prometheus": prom, "loki": loki, "tempo": tempo}[ds](q)
                    except Exception as e:  # noqa: BLE001
                        st, n = f"ERROR {str(e)[:80]}", -1
                    # константи (vector(...)) і пороги мають давати 1; порожнеча = проблема
                    flag = "ok  " if st == "success" and n > 0 else "EMPTY" if st == "success" else "FAIL "
                    if flag != "ok  ":
                        bad += 1
                        print(f"{flag} {d['uid']:18} | {p['title'][:40]:40} | n={n} | {q[:110]}")
        print(f"\nперевірено запитів: {total}, порожніх або з помилкою: {bad}")
    finally:
        for p in pfs:
            p.terminate()
    return 1 if bad else 0


if __name__ == "__main__":
    sys.exit(main())
