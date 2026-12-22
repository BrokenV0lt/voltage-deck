# Voltage Deck boot.py — runs once when the deck is plugged in, before code.py.
# Normal use: the deck is just a keyboard named "Voltage Deck" (no drive pops up, no serial port).
# Maintenance: HOLD K1 WHILE PLUGGING IN and the CIRCUITPY drive appears so the app can set it up or update it.
# Recovery if anything goes wrong: hold BOOTSEL while plugging in and reinstall CircuitPython.
import board, digitalio, storage, usb_cdc, usb_hid

maintenance = False
try:
    k1 = digitalio.DigitalInOut(board.GP11)          # K1 (top-left key)
    k1.switch_to_input(pull=digitalio.Pull.UP)
    maintenance = not k1.value                      # pressed = pulled to ground
    k1.deinit()
except Exception as e:
    print("K1 check failed, keeping the drive visible:", e)
    maintenance = True                              # never lock the user out

try:
    import supervisor
    supervisor.set_usb_identification(manufacturer="BrokenV0lt", product="Voltage Deck")
except Exception as e:
    print("USB name not set:", e)

try:
    import usb_midi
    usb_midi.disable()
except Exception:
    pass

usb_hid.enable((usb_hid.Device.KEYBOARD, usb_hid.Device.CONSUMER_CONTROL))

if maintenance:
    print("Voltage Deck: maintenance mode (K1 held) - drive visible")
else:
    storage.disable_usb_drive()
    usb_cdc.disable()
    print("Voltage Deck: normal mode - keyboard only")
