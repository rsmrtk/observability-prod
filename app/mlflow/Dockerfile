FROM public.ecr.aws/docker/library/python:3.12-slim
RUN pip install --no-cache-dir mlflow==3.5.1 psycopg2-binary==2.9.10 boto3==1.40.50 "sqlalchemy>=2.0.40,<2.1" \
 && useradd -u 10001 -m mlflow
USER 10001
EXPOSE 5000
