# Base image pinned by multi-arch index digest. Bump the tag together with
# service-ml/.python-version.
FROM python:3.15.3-slim@sha256:b70a7fb3e60ceaf202ec9643be7d05cfddd334840ec58c54cda64242d743e41d AS builder

ENV PIP_NO_CACHE_DIR=1 \
	PIP_DISABLE_PIP_VERSION_CHECK=1

WORKDIR /build

COPY requirements.txt .
# The test suites bundled with numpy, scipy and scikit-learn are never
# imported at runtime; dropping them saves about 64 MB.
RUN pip install --prefix=/install -r requirements.txt \
	&& find /install -depth -type d -name tests -path '*/site-packages/*' -exec rm -rf {} +

FROM python:3.15.3-slim@sha256:b70a7fb3e60ceaf202ec9643be7d05cfddd334840ec58c54cda64242d743e41d

# Bytecode for the libraries is compiled in the builder; the app code is
# small and root-owned, so nothing tries to write __pycache__ at runtime.
ENV PYTHONDONTWRITEBYTECODE=1

RUN useradd --create-home --uid 1000 --shell /usr/sbin/nologin appuser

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

HEALTHCHECK CMD python -c "import urllib.request; urllib.request.urlopen('http://127.0.0.1:8000/api/healthz', timeout=3)" || exit 1

CMD ["uvicorn", "app.main:app", "--host", "0.0.0.0", "--port", "8000"]
