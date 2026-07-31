import logging
import os
import pickle

try:
    from app.model import build_and_train_model
except ImportError:
    from model import build_and_train_model


def train_model():
    current_dir = os.path.dirname(__file__)
    model_path = os.path.join(current_dir, "data", "model.pkl")

    model = build_and_train_model()

    with open(model_path, "wb") as f:
        pickle.dump(model, f)

    logging.getLogger(__name__).info(
        "Saved trained model to disk",
        extra={"path": model_path},
    )


if __name__ == "__main__":
    train_model()
