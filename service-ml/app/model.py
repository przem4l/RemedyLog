from sklearn.feature_extraction.text import TfidfVectorizer
from sklearn.naive_bayes import MultinomialNB
from sklearn.pipeline import make_pipeline


class TicketClassifier:
    def __init__(self):
        self.model = make_pipeline(TfidfVectorizer(), MultinomialNB())
        self._train_dummy_data()

    def _train_dummy_data(self):
        training_texts = [
            "Printer is out of paper on the 2nd floor",
            "My mouse is broken and double clicks",
            "The monitor won't turn on, the screen is black",
            "Keyboard is missing the spacebar key",
            "The laptop battery drains in 10 minutes",
            "Cannot connect to the office wifi",
            "The VPN connection drops every 5 minutes",
            "Internet is completely down in the conference room",
            "Cannot reach the internal network shares",
            "Router is flashing red and I have no connection",
            "Forgot my active directory password",
            "Microsoft Word keeps crashing when I save",
            "Windows is showing a blue screen of death",
            "My email client is not receiving new messages",
            "Cannot install the new software update",
        ]

        training_labels = [
            "Hardware",
            "Hardware",
            "Hardware",
            "Hardware",
            "Hardware",
            "Network",
            "Network",
            "Network",
            "Network",
            "Network",
            "Software",
            "Software",
            "Software",
            "Software",
            "Software",
        ]

        self.model.fit(training_texts, training_labels)

    def predict(self, text: str) -> str:
        return self.model.predict([text])[0]


classifier = TicketClassifier()
