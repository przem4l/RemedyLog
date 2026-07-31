import csv
import logging
import os
import pickle
from typing import Optional
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.naive_bayes import MultinomialNB
from sklearn.pipeline import make_pipeline

__all__ = [
    "TicketClassifier",
    "classifier",
    "load_dataset",
    "build_and_train_model",
]

logger = logging.getLogger(__name__)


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


class TicketClassifier:
    def __init__(self):
        current_dir = os.path.dirname(__file__)
        model_path = os.path.join(current_dir, "data", "model.pkl")

        if os.path.exists(model_path):
            with open(model_path, "rb") as f:
                self.model = pickle.load(f)
            logger.info(
                "Loaded pretrained classifier model",
                extra={
                    "source": model_path,
                    "num_classes": len(self.model.classes_),
                },
            )
        else:
            self.model = build_and_train_model()

    def predict(self, text: str) -> dict[str, str]:
        probs = self.model.predict_proba([text])[0]
        classes = self.model.classes_
        category_probs = {}
        best_exact_class = None
        best_exact_prob = 0.0

        for cls_name, prob in zip(classes, probs):
            cat, subcat = cls_name.split(":")

            category_probs[cat] = category_probs.get(cat, 0.0) + prob

            if prob > best_exact_prob:
                best_exact_prob = prob
                best_exact_class = cls_name

        best_cat = max(category_probs, key=category_probs.get)
        best_cat_prob = category_probs[best_cat]

        if best_cat_prob < 0.40:
            return {"category": "Other"}

        if best_exact_prob < 0.15:
            return {"category": best_cat}

        cat, subcat = best_exact_class.split(":")
        return {"category": cat, "subcategory": subcat}


classifier = TicketClassifier()
