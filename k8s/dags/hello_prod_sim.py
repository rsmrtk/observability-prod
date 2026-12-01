"""Мінімальний DAG для перевірки KubernetesExecutor: кожне завдання виконується в окремому поді."""
from datetime import datetime
import socket

from airflow.sdk import dag, task


@dag(dag_id="hello_prod_sim", start_date=datetime(2026, 1, 1), schedule=None, catchup=False)
def hello():
    @task
    def extract():
        return {"host": socket.gethostname(), "rows": 3}

    @task
    def load(payload: dict):
        print(f"loaded {payload['rows']} rows, extract ran on pod {payload['host']}, load on {socket.gethostname()}")

    load(extract())


hello()
