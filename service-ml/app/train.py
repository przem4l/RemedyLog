import csv
import os
import pickle
import logging
from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.naive_bayes import MultinomialNB
from sklearn.pipeline import make_pipeline


def train_model():
    current_dir = os.path.dirname(__file__)
    csv_path = os.path.join(current_dir, "data.csv")
    model_path = os.path.join(current_dir, "model.pkl")

    training_texts = []
    training_labels = []

    with open(csv_path, mode="r", encoding="utf-8") as file:
        reader = csv.DictReader(file)
        for row in reader:
            training_texts.append(row["text"])
            training_labels.append(f"{row['category']}:{row['subcategory']}")

    model = make_pipeline(TfidfVectorizer(stop_words="english"), MultinomialNB())
    model.fit(training_texts, training_labels)

    with open(model_path, "wb") as f:
        pickle.dump(model, f)
    
    logging.getLogger(__name__).info("Model trained", extra={"path": model_path})


if __name__ == "__main__":
    train_model()
