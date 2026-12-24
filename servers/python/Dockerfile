# Build from the repository root: docker build -f servers/python/Dockerfile -t mpbench-python-server .
# The unit tests run in the "test" stage. The final image copies the code from that stage,
# so a failed test stops the build.
ARG PYTHON_IMAGE=python:3.13-slim

FROM ${PYTHON_IMAGE} AS test
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1 PIP_NO_CACHE_DIR=1 PIP_DISABLE_PIP_VERSION_CHECK=1
WORKDIR /repo/servers/python
COPY servers/python/requirements.txt ./
RUN pip install --prefix=/install -r requirements.txt
# The tests read protocol/constants.json and protocol/vectors/packets.json at the same relative path as in the repo.
COPY protocol/constants.json /repo/protocol/constants.json
COPY protocol/vectors/packets.json /repo/protocol/vectors/packets.json
COPY servers/python/ ./
RUN cp -r /install/. /usr/local/ && python -m unittest discover -s tests -t . -v

FROM ${PYTHON_IMAGE}
ENV PYTHONDONTWRITEBYTECODE=1 PYTHONUNBUFFERED=1
WORKDIR /app
COPY --from=test /install /usr/local
COPY --from=test /repo/servers/python/mpbench ./mpbench
COPY --from=test /repo/servers/python/server.py ./server.py
ENTRYPOINT ["python", "/app/server.py"]
