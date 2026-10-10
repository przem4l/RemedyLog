import pytest

from app.model import classifier

OBVIOUS_CASES = [
    (
        "The mouse stopped working",
        "Pointer does not move at all",
        "Hardware",
    ),
    (
        "My pointer is frozen",
        "I cannot click anything on the desktop",
        "Hardware",
    ),
    (
        "The docking station has no video",
        "HDMI out from the dock stays blank",
        "Hardware",
    ),
    (
        "Forgot wifi password",
        "Need the guest wireless credentials for a visitor",
        "Network",
    ),
    (
        "DHCP is not handing out addresses",
        "Phones and laptops get APIPA on this floor",
        "Network",
    ),
    (
        "Wireless password was rotated",
        "Staff laptops still have the old PSK",
        "Network",
    ),
    (
        "Word cannot print",
        "Print dialog in Word hangs forever",
        "Software",
    ),
    (
        "Cannot join the domain",
        "Laptop was reimaged and domain join fails",
        "Software",
    ),
]


@pytest.mark.parametrize("title,description,category", OBVIOUS_CASES)
def test_obvious_tickets_get_the_right_category(title, description, category):
    result = classifier.predict(f"{title}. {description}")
    assert result["category"] == category
