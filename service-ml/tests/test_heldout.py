from app.model import classifier, load_dataset

# Phrases that must not appear in data.csv. Category-level score only;
# the corpus is small, so the floor is loose.

HELDOUT_MIN_ACCURACY = 0.65

HELDOUT_CASES = [
    ("The laptop will not boot past the logo", "Hardware"),
    ("Notebook shuts down when I pick it up", "Hardware"),
    ("Replacement battery does not charge past 12 percent", "Hardware"),
    ("Built-in speakers crackle on every call", "Hardware"),
    ("The second monitor stays black after sleep", "Hardware"),
    ("Display colors invert after I close the lid", "Hardware"),
    ("Office printer queues jobs but never releases them", "Hardware"),
    ("The copier says replace the fuser kit", "Hardware"),
    ("USB webcam shows a yellow bang in device manager", "Hardware"),
    ("Wireless keyboard pairs then drops every minute", "Hardware"),
    ("The laptop hinge is loose and the screen wobbles", "Hardware"),
    ("Fingerprint reader on the notebook stopped recognizing me", "Hardware"),
    ("The projector cable works but the HDMI dongle does not", "Hardware"),
    ("Guest wifi asks for a portal login that never loads", "Network"),
    ("Office wireless works on phones but not on laptops", "Network"),
    ("VPN connects then cannot reach the file server", "Network"),
    ("Remote access tunnel dies when I open a large download", "Network"),
    ("The floor switch reboots itself every hour", "Network"),
    ("Packet loss on the wired desk drop is above 20 percent", "Network"),
    ("Internal wiki times out from every VLAN", "Network"),
    ("The Z share maps then disconnects after five minutes", "Network"),
    ("DNS for intranet.company.local returns NXDOMAIN", "Network"),
    ("VoIP handset will not register after the WAN blip", "Network"),
    ("SSL VPN MFA succeeds but split tunnel has no routes", "Network"),
    ("Wireless roaming between access points drops the call", "Network"),
    ("WiFi 6 laptop sees the SSID then fails 802.1X", "Network"),
    ("Excel workbook corrupts when I add a pivot cache", "Software"),
    ("Outlook calendar invites duplicate for the whole team", "Software"),
    ("Teams meeting lobby never admits external guests", "Software"),
    ("Word mail merge writes blank fields from the data source", "Software"),
    ("PowerPoint video on slide 4 plays with no audio", "Software"),
    ("Domain password change is rejected as not complex enough", "Software"),
    ("New starter cannot log on until we reset the AD flag", "Software"),
    ("Outlook search index rebuild never finishes", "Software"),
    ("Teams desktop client stays on the splash screen", "Software"),
    ("Excel CSV import turns long IDs into scientific notation", "Software"),
    ("Word track changes cannot accept a single revision", "Software"),
    ("PowerPoint presenter view opens on the wrong screen", "Software"),
    ("Cannot add a machine to the domain after the name change", "Software"),
    ("Outlook offline cache is stuck and new mail never arrives", "Software"),
]


def test_heldout_texts_are_not_in_the_training_csv():
    trained = {text.strip().lower() for text in load_dataset()[0]}
    overlap = [text for text, _ in HELDOUT_CASES if text.strip().lower() in trained]
    assert overlap == []


def test_heldout_category_accuracy():
    assert len(HELDOUT_CASES) >= 30
    missed = []
    for text, want in HELDOUT_CASES:
        got = classifier.predict(text)["category"]
        if got != want:
            missed.append(f"{want}->{got}: {text}")
    hits = len(HELDOUT_CASES) - len(missed)
    accuracy = hits / len(HELDOUT_CASES)
    assert accuracy >= HELDOUT_MIN_ACCURACY, (
        f"held-out accuracy {accuracy:.0%} ({hits}/{len(HELDOUT_CASES)}); "
        f"missed {missed[:8]}"
    )
