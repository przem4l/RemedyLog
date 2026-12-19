"""Claims from README, docs/usage.md and docs/architecture.md about the classifier."""

import csv
import os

import numpy as np
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.naive_bayes import MultinomialNB
from sklearn.pipeline import Pipeline

from app import model as model_module
from app.model import (
    CATEGORY_THRESHOLD,
    SUBCATEGORY_THRESHOLD,
    TicketClassifier,
    build_and_train_model,
    classifier,
    select_category,
)
from tests.test_heldout import HELDOUT_CASES
from tests.test_obvious_cases import OBVIOUS_CASES

APP_DIR = os.path.join(os.path.dirname(__file__), "..", "app")
DATA_CSV = os.path.join(APP_DIR, "data", "data.csv")
REQUIREMENTS = os.path.join(os.path.dirname(__file__), "..", "requirements.txt")


def _dataset_labels() -> list[str]:
    with open(DATA_CSV, encoding="utf-8") as f:
        return [f"{r['category']}:{r['subcategory']}" for r in csv.DictReader(f)]


def test_shipped_model_is_tfidf_and_multinomial_nb():
    model = classifier.model
    assert isinstance(model, Pipeline)
    steps = [type(step) for _, step in model.steps]
    assert steps == [TfidfVectorizer, MultinomialNB]


def test_shipped_model_matches_a_fresh_retrain():
    shipped = classifier.model
    assert shipped.named_steps["tfidfvectorizer"].stop_words == "english"
    fresh = build_and_train_model()
    texts = [text for text, _ in HELDOUT_CASES] + [
        f"{title}. {description}" for title, description, _ in OBVIOUS_CASES
    ]
    assert list(shipped.classes_) == list(fresh.classes_)
    assert np.allclose(shipped.predict_proba(texts), fresh.predict_proba(texts))


def test_missing_model_file_trains_from_the_dataset(monkeypatch):
    def no_pickle(path):
        raise AssertionError(f"joblib.load called for {path}")

    monkeypatch.setattr(model_module.os.path, "exists", lambda path: False)
    monkeypatch.setattr(model_module.joblib, "load", no_pickle)
    fallback = TicketClassifier()
    assert isinstance(fallback.model, Pipeline)
    assert sorted(fallback.model.classes_) == sorted(set(_dataset_labels()))


def test_dataset_has_the_readme_row_count():
    assert len(_dataset_labels()) == 1227


def test_shipped_model_knows_exactly_the_dataset_labels():
    assert sorted(classifier.model.classes_) == sorted(set(_dataset_labels()))


def test_category_threshold_boundary():
    assert CATEGORY_THRESHOLD == 0.40
    classes = ["Network:Wifi", "Hardware:Printer", "Software:Word"]
    below = select_category(classes, [0.39, 0.31, 0.30])
    assert below == {"category": "Other", "category_confidence": 0.39}
    at = select_category(classes, [0.40, 0.30, 0.30])
    assert at["category"] == "Network"


def test_subcategory_threshold_boundary():
    assert SUBCATEGORY_THRESHOLD == 0.15
    classes = ["Network:Wifi", "Network:VPN", "Network:LAN", "Network:Router"]
    weak = select_category(classes, [0.14, 0.14, 0.14, 0.14])
    assert weak == {"category": "Network", "category_confidence": 0.56}
    at = select_category(classes, [0.15, 0.14, 0.14, 0.14])
    assert at["subcategory"] == "Wifi"
    assert at["subcategory_confidence"] == 0.15


def test_no_llm_dependency():
    with open(REQUIREMENTS, encoding="utf-8") as f:
        packages = {
            line.split("==")[0].strip().lower()
            for line in f
            if line.strip() and not line.startswith("#")
        }
    llm = {"openai", "anthropic", "transformers", "torch", "langchain", "llama-cpp"}
    assert packages.isdisjoint(llm)
    assert "scikit-learn" in packages
