from fastapi.testclient import TestClient
from app.main import app

client = TestClient(app)


def test_healthz():
    response = client.get("api/healthz")
    assert response.status_code == 200
    assert response.json() == {"status": "ok"}


def test_metrics():
    response = client.get("/metrics")
    assert response.status_code == 200
    body = response.text
    assert "# HELP" in body or "python_info" in body


def test_categorize_network_wifi():
    payload = {
        "title": "Cannot connect to the main office wifi network",
        "description": "Wifi signal is extremely weak and keeps disconnecting",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert data["category"] == "Network"
    assert data["subcategory"] == "Wifi"


def test_categorize_hardware_printer():
    payload = {
        "title": "Printer is out of paper",
        "description": "Paper jam in the main office printer",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert data["category"] == "Hardware"
    assert data["subcategory"] == "Printer"


def test_categorize_software_word():
    payload = {
        "title": "Microsoft Word keeps crashing",
        "description": "Word document is corrupted and cannot be opened",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert data["category"] == "Software"
    assert data["subcategory"] == "Word"


def test_categorize_unknown_fallback():
    payload = {
        "title": "Requesting financial audit report for Q3",
        "description": "Please provide the latest financial statements "
        "and budget forecasts for the next quarter.",
    }
    response = client.post("/api/ml/categorize", json=payload)

    assert response.status_code == 200
    data = response.json()
    assert data["category"] == "Other"
    assert "subcategory" not in data


def test_categorize_empty_payload_validation():
    response = client.post("/api/ml/categorize", json={})
    assert response.status_code == 422


def test_categorize_missing_description_validation():
    payload = {"title": "Test Title"}
    response = client.post("/api/ml/categorize", json=payload)
    assert response.status_code == 422


def test_categorize_empty_title_validation():
    payload = {"title": "", "description": "Valid description"}
    response = client.post("/api/ml/categorize", json=payload)
    assert response.status_code == 422
