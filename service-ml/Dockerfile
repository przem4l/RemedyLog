# Base image pinned by multi-arch index digest. Bump the tag together with
# service-ml/.python-version.
FROM python:3.14.11-slim@sha256:03d49e06b761277805c529646a538515c22d7b1e2240fc62b704b0e027a2ae2e AS builder

ENV PIP_NO_CACHE_DIR=1 \
	PIP_DISABLE_PIP_VERSION_CHECK=1

WORKDIR /build

COPY requirements.txt .
# The test suites bundled with numpy, scipy and scikit-learn are never
# imported at runtime; dropping them saves about 64 MB.
RUN pip install --prefix=/install -r requirements.txt \
	&& find /install -depth -type d -name tests -path '*/site-packages/*' -exec rm -rf {} +

FROM python:3.14.11-slim@sha256:03d49e06b761277805c529646a538515c22d7b1e2240fc62b704b0e027a2ae2e

# Bytecode for the libraries is compiled in the builder; the app code is
# small and root-owned, so nothing tries to write __pycache__ at runtime.
ENV PYTHONDONTWRITEBYTECODE=1

# The service installs nothing at runtime, so pip (the only package the base
# image ships, with its vendored dependencies and the pip/pip3 entry points)
# is removed; that also drops the CVEs scanners report in pip's vendored code.
RUN python -m pip uninstall --yes --disable-pip-version-check pip \
	&& useradd --create-home --uid 1000 --shell /usr/sbin/nologin appuser

WORKDIR /app

# Libraries and app code (including the bundled model) are root-owned and
# read-only for appuser; the service writes no files.
COPY --from=builder /install /usr/local
COPY app/ ./app/

USER appuser

EXPOSE 8000

ARG GIT_SHA=unknown
ARG BUILD_TIME=unknown
ENV GIT_SHA=${GIT_SHA}
ENV BUILD_TIME=${BUILD_TIME}

# Shell form on purpose (DL3025): "|| exit 1" maps any failure to the
# unhealthy status 1, since Docker reserves exit code 2.
# hadolint ignore=DL3025
HEALTHCHECK CMD python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/api/healthz', timeout=3)" || exit 1

CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000"]
