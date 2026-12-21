//go:build darwin

package keyboard

// KeyCode is a virtual key code: a physical key position, not a character.
type KeyCode uint16

// Values from Carbon's Events.h (kVK_*). They are positions on the keyboard, so
// the same code means different characters on AZERTY or Dvorak.
const (
	keyReturn        KeyCode = 0x24
	keyKeypadEnter   KeyCode = 0x4C
	keyTab           KeyCode = 0x30
	keySpace         KeyCode = 0x31
	keyDelete        KeyCode = 0x33
	keyEscape        KeyCode = 0x35
	keyForwardDelete KeyCode = 0x75
	keyHome          KeyCode = 0x73
	keyEnd           KeyCode = 0x77
	keyPageUp        KeyCode = 0x74
	keyPageDown      KeyCode = 0x79
	keyLeftArrow     KeyCode = 0x7B
	keyRightArrow    KeyCode = 0x7C
	keyDownArrow     KeyCode = 0x7D
	keyUpArrow       KeyCode = 0x7E
	keyF1            KeyCode = 0x7A
	keyF2            KeyCode = 0x78
	keyF3            KeyCode = 0x63
	keyF4            KeyCode = 0x76
	keyF5            KeyCode = 0x60
	keyF6            KeyCode = 0x61
	keyF7            KeyCode = 0x62
	keyF8            KeyCode = 0x64
	keyF9            KeyCode = 0x65
	keyF10           KeyCode = 0x6D
	keyF11           KeyCode = 0x67
	keyF12           KeyCode = 0x6F
)
