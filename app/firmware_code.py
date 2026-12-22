# Voltage Deck v2 firmware - CircuitPython for Raspberry Pi Pico (RP2040)
# Every key is programmable: set the keys in the Voltage Deck app (or by hand in keys.json).
# No extra libraries needed. The Pico shows up as a normal USB keyboard + media keys.
#
# keys.json lives next to this file on the CIRCUITPY drive. Saving it restarts the deck with the new setup.
# If keys.json is missing or broken, the deck falls back to the original OBS layout and the LED blinks fast.

import time, json, board, digitalio, usb_hid

VERSION = 2

# ---------- hardware: key -> Pico pin (fixed by the circuit board) ----------
PINS = [board.GP11, board.GP8, board.GP5, board.GP2,      # K1  K2  K3  K4
        board.GP12, board.GP9, board.GP6, board.GP3,      # K5  K6  K7  K8
        board.GP13, board.GP10, board.GP7, board.GP4]     # K9  K10 K11 K12

# ---------- HID tables ----------
MODS = {"CTRL": 0x01, "SHIFT": 0x02, "ALT": 0x04, "WIN": 0x08,
        "RCTRL": 0x10, "RSHIFT": 0x20, "RALT": 0x40, "RWIN": 0x80}
KEYS = {"ENTER": 0x28, "ESC": 0x29, "BACKSPACE": 0x2A, "TAB": 0x2B, "SPACE": 0x2C, "MINUS": 0x2D,
        "EQUAL": 0x2E, "LBRACKET": 0x2F, "RBRACKET": 0x30, "BACKSLASH": 0x31, "SEMICOLON": 0x33,
        "QUOTE": 0x34, "GRAVE": 0x35, "COMMA": 0x36, "PERIOD": 0x37, "SLASH": 0x38, "CAPSLOCK": 0x39,
        "PRINTSCREEN": 0x46, "SCROLLLOCK": 0x47, "PAUSE": 0x48, "INSERT": 0x49, "HOME": 0x4A,
        "PAGEUP": 0x4B, "DELETE": 0x4C, "END": 0x4D, "PAGEDOWN": 0x4E, "RIGHT": 0x4F, "LEFT": 0x50,
        "DOWN": 0x51, "UP": 0x52, "MENU": 0x65,
        "NUM0": 0x62, "NUM1": 0x59, "NUM2": 0x5A, "NUM3": 0x5B, "NUM4": 0x5C, "NUM5": 0x5D,
        "NUM6": 0x5E, "NUM7": 0x5F, "NUM8": 0x60, "NUM9": 0x61, "NUMPLUS": 0x57, "NUMMINUS": 0x56,
        "NUMSTAR": 0x55, "NUMSLASH": 0x54, "NUMENTER": 0x58, "NUMPERIOD": 0x63}
for i in range(26): KEYS[chr(65 + i)] = 0x04 + i                    # A-Z
for i in range(1, 10): KEYS[str(i)] = 0x1D + i                      # 1-9
KEYS["0"] = 0x27
for i in range(1, 13): KEYS["F%d" % i] = 0x39 + i                   # F1-F12
for i in range(13, 25): KEYS["F%d" % i] = 0x68 + (i - 13)           # F13-F24
MEDIA = {"PLAY_PAUSE": 0xCD, "NEXT": 0xB5, "PREV": 0xB6, "STOP": 0xB7, "MUTE": 0xE2,
         "VOL_UP": 0xE9, "VOL_DOWN": 0xEA}

# US keyboard layout for typing text: char -> (keycode, shift)
CHARS = {" ": (0x2C, 0), "\n": (0x28, 0), "\t": (0x2B, 0)}
for i in range(26):
    CHARS[chr(97 + i)] = (0x04 + i, 0); CHARS[chr(65 + i)] = (0x04 + i, 1)
for d, c in zip("1234567890", range(0x1E, 0x28)): CHARS[d] = (c, 0)
for s, c in zip("!@#$%^&*()", range(0x1E, 0x28)): CHARS[s] = (c, 1)
for plain, shifted, code in (("-", "_", 0x2D), ("=", "+", 0x2E), ("[", "{", 0x2F), ("]", "}", 0x30),
                             ("\\", "|", 0x31), (";", ":", 0x33), ("'", '"', 0x34), ("`", "~", 0x35),
                             (",", "<", 0x36), (".", ">", 0x37), ("/", "?", 0x38)):
    CHARS[plain] = (code, 0); CHARS[shifted] = (code, 1)

kbd = cc = None
for d in usb_hid.devices:
    if d.usage_page == 0x01 and d.usage == 0x06: kbd = d
    if d.usage_page == 0x0C and d.usage == 0x01: cc = d

def kb(mods, codes=()):
    r = bytearray(8); r[0] = mods
    for i, c in enumerate(codes[:6]): r[2 + i] = c
    kbd.send_report(r)

def hotkey(names, hold=0.08):
    mods, codes = 0, []
    for n in names:
        n = str(n).upper()
        if n in MODS: mods |= MODS[n]
        elif n in KEYS: codes.append(KEYS[n])
    kb(mods, codes); time.sleep(hold); kb(0)

def type_text(text, enter=False):
    for ch in text:
        if ch in CHARS:
            code, sh = CHARS[ch]
            kb(0x02 if sh else 0, [code]); time.sleep(0.008); kb(0); time.sleep(0.008)
    if enter: hotkey(["ENTER"], 0.03)

def media(name):
    if cc is None or name not in MEDIA: return
    u = MEDIA[name]
    cc.send_report(bytes([u & 0xFF, u >> 8])); time.sleep(0.03); cc.send_report(b"\x00\x00")

# ---------- config ----------
def default_config():
    names = ["START", "GAME", "BRB", "END", "MIC OFF", "MIC ON", "GAME OFF", "GAME ON",
             "REC", "STOP REC", "GO LIVE", "END LIVE"]
    return {"version": 2, "pages": [{"name": "OBS", "keys": [
        {"label": names[i], "action": {"type": "hotkey", "keys": ["CTRL", "SHIFT", "F%d" % (i + 1)]}}
        for i in range(12)]}]}

class _NoLED:                      # boards without a plain GPIO LED (or with an RGB one) still work
    value = False
try:
    led = digitalio.DigitalInOut(board.LED); led.switch_to_output(False)
except Exception:
    led = _NoLED()
def blink(n, on=0.12, off=0.12):
    for _ in range(n):
        led.value = True; time.sleep(on); led.value = False; time.sleep(off)

config_ok = True
try:
    with open("/keys.json") as f:
        cfg = json.load(f)
    pages = cfg["pages"]
    assert 1 <= len(pages) <= 8 and all(len(p["keys"]) == 12 for p in pages)
except Exception as e:
    print("keys.json problem, using OBS defaults:", e)
    cfg, config_ok = default_config(), False
    pages = cfg["pages"]

page = 0
toggles = {}   # (page, key) -> next side (0 = a, 1 = b)

def run(action, where):
    global page
    t = action.get("type", "none")
    if t == "hotkey": hotkey(action.get("keys", []))
    elif t == "text": type_text(action.get("text", ""), action.get("enter", False))
    elif t == "media": media(action.get("code", ""))
    elif t == "delay": time.sleep(min(float(action.get("seconds", 0.1)), 10))
    elif t == "macro":
        for step in action.get("steps", []):
            if step.get("type") in ("macro", "toggle", "page"): continue   # keep macros simple
            run(step, where); time.sleep(0.02)
    elif t == "toggle":
        side = toggles.get(where, 0)
        run(action.get("b" if side else "a", {}), where)
        toggles[where] = 1 - side
    elif t == "page":
        to = action.get("to", "next")
        if to == "next": page = (page + 1) % len(pages)
        elif to == "prev": page = (page - 1) % len(pages)
        else: page = max(0, min(len(pages) - 1, int(to) - 1))
        blink(page + 1, 0.08, 0.1)           # LED blinks once per page number

# ---------- main loop ----------
ios = []
for p in PINS:
    io = digitalio.DigitalInOut(p); io.switch_to_input(pull=digitalio.Pull.UP); ios.append(io)
state = [True] * 12
changed = [0.0] * 12
DEBOUNCE = 0.02

time.sleep(0.5)
blink(2 if config_ok else 8, 0.1 if config_ok else 0.04, 0.1 if config_ok else 0.04)
print("Voltage Deck v%d ready - %d page(s), config %s" % (VERSION, len(pages), "OK" if config_ok else "DEFAULT"))

# After the app writes new files (setup or update), CircuitPython only reloads code.py, but boot.py — which
# hides the drive — runs only on a real restart. So restart once, and the deck comes back as just a keyboard.
try:
    import supervisor, microcontroller
    if supervisor.runtime.run_reason == supervisor.RunReason.AUTO_RELOAD and cfg.get("mode") == "pc-app":
        time.sleep(1.5)                     # let Windows finish writing before the drive goes away
        microcontroller.reset()
except Exception as e:
    print("restart skipped:", e)

while True:
    now = time.monotonic()
    for i, io in enumerate(ios):
        v = io.value
        if v != state[i] and now - changed[i] > DEBOUNCE:
            state[i] = v; changed[i] = now
            if not v:
                led.value = True
                try:
                    run(pages[page]["keys"][i].get("action", {}), (page, i))
                except Exception as e:
                    print("K%d error:" % (i + 1), e)
                led.value = False
    time.sleep(0.002)
