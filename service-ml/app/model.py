import csv
import logging
import os
from typing import Optional

import joblib
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.naive_bayes import MultinomialNB
from sklearn.pipeline import make_pipeline

__all__ = [
    "TicketClassifier",
    "classifier",
    "load_dataset",
    "build_and_train_model",
    "select_category",
]

logger = logging.getLogger(__name__)

CATEGORY_THRESHOLD = 0.40
SUBCATEGORY_THRESHOLD = 0.15


def load_dataset(csv_path: Optional[str] = None) -> tuple[list[str], list[str]]:
    if csv_path is None:
        current_dir = os.path.dirname(__file__)
        csv_path = os.path.join(current_dir, "data", "data.csv")

    training_texts = []
    training_labels = []

    with open(csv_path, mode="r", encoding="utf-8") as file:
        reader = csv.DictReader(file)
        for row in reader:
            training_texts.append(row["text"])
            training_labels.append(f"{row['category']}:{row['subcategory']}")

    return training_texts, training_labels


def build_and_train_model(csv_path: Optional[str] = None):
    training_texts, training_labels = load_dataset(csv_path)
    model = make_pipeline(TfidfVectorizer(stop_words="english"), MultinomialNB())
    model.fit(training_texts, training_labels)
    accuracy = round(float(model.score(training_texts, training_labels)), 4)
    logger.info(
        "Built and trained classification model",
        extra={
            "num_samples": len(training_texts),
            "num_classes": len(model.classes_),
            "training_accuracy": accuracy,
        },
    )
    return model


def _confidence(prob: float) -> float:
    return max(0.0, min(1.0, round(float(prob), 4)))


def select_category(classes, probs) -> dict[str, str | float]:
    category_probs: dict[str, float] = {}
    best_sub_by_cat: dict[str, tuple[str, float]] = {}

    for cls_name, prob in zip(classes, probs):
        cat, subcat = cls_name.split(":")
        category_probs[cat] = category_probs.get(cat, 0.0) + prob
        prev = best_sub_by_cat.get(cat)
        if prev is None or prob > prev[1]:
            best_sub_by_cat[cat] = (subcat, float(prob))

    best_cat = max(category_probs, key=category_probs.get)
    best_cat_prob = _confidence(category_probs[best_cat])

    if best_cat_prob < CATEGORY_THRESHOLD:
        return {"category": "Other", "category_confidence": best_cat_prob}

    subcat, sub_prob = best_sub_by_cat[best_cat]
    sub_prob = _confidence(sub_prob)
    if sub_prob < SUBCATEGORY_THRESHOLD:
        return {"category": best_cat, "category_confidence": best_cat_prob}

    return {
        "category": best_cat,
        "subcategory": subcat,
        "category_confidence": best_cat_prob,
        "subcategory_confidence": sub_prob,
    }


class TicketClassifier:
    def __init__(self):
        current_dir = os.path.dirname(__file__)
        model_path = os.path.join(current_dir, "data", "model.pkl")

        if os.path.exists(model_path):
            self.model = joblib.load(model_path)
            logger.info(
                "Loaded pretrained classifier model",
                extra={
                    "source": model_path,
                    "num_classes": len(self.model.classes_),
                },
            )
        else:
            self.model = build_and_train_model()

    def predict(self, text: str) -> dict[str, str | float]:
        probs = self.model.predict_proba([text])[0]
        return select_category(self.model.classes_, probs)


classifier = TicketClassifier()
