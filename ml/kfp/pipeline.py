"""Мінімальний справжній пайплайн KFP v2: генерація даних, навчання, оцінка, лог у MLflow."""
from kfp import dsl, compiler

BASE = "public.ecr.aws/docker/library/python:3.12-slim"


@dsl.component(base_image=BASE, packages_to_install=["scikit-learn==1.5.2", "pandas==2.2.3"])
def make_data(n: int, out: dsl.Output[dsl.Dataset]):
    import pandas as pd
    from sklearn.datasets import make_classification
    X, y = make_classification(n_samples=n, n_features=8, random_state=7)
    df = pd.DataFrame(X); df["y"] = y
    df.to_csv(out.path, index=False)


@dsl.component(base_image=BASE, packages_to_install=["scikit-learn==1.5.2", "pandas==2.2.3", "joblib==1.4.2"])
def train(data: dsl.Input[dsl.Dataset], model: dsl.Output[dsl.Model], c: float = 1.0) -> float:
    import joblib, pandas as pd
    from sklearn.linear_model import LogisticRegression
    from sklearn.model_selection import train_test_split
    from sklearn.metrics import roc_auc_score
    df = pd.read_csv(data.path)
    Xtr, Xte, ytr, yte = train_test_split(df.drop(columns="y"), df["y"], random_state=7)
    m = LogisticRegression(C=c, max_iter=500).fit(Xtr, ytr)
    joblib.dump(m, model.path)
    return float(roc_auc_score(yte, m.predict_proba(Xte)[:, 1]))


@dsl.component(base_image=BASE, packages_to_install=["mlflow-skinny==3.5.1"])
def log_to_mlflow(auc: float, c: float, tracking_uri: str) -> str:
    import mlflow
    mlflow.set_tracking_uri(tracking_uri)
    mlflow.set_experiment("kfp-demo")
    with mlflow.start_run() as r:
        mlflow.log_param("C", c)
        mlflow.log_metric("auc", auc)
        return r.info.run_id


@dsl.pipeline(name="train-and-log")
def pipeline(n: int = 2000, c: float = 1.0, tracking_uri: str = "http://mlflow.mlflow:5000"):
    d = make_data(n=n)
    t = train(data=d.outputs["out"], c=c)
    log_to_mlflow(auc=t.outputs["Output"], c=c, tracking_uri=tracking_uri)


if __name__ == "__main__":
    compiler.Compiler().compile(pipeline, "pipeline.yaml")
