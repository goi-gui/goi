package platform

import "sync/atomic"

// The platform description of a design's `keyboardType`: the shape the
// on-screen keyboard takes, not the characters the field accepts.
//
// SDL 3.2 and newer take this at SDL_StartTextInputWithProperties: SDL's own
// type covers text, names, e-mail, passwords and numbers, and Android takes an
// exact InputType for the rest (phone, URL, an address, a date). The values are
// spelled out here because the stripped Android build has no cgo headers and
// the SDL bindings keep no constants.
type textInput struct {
	// sdl is an SDL_TextInputType, which iOS and the web map to their own
	// keyboards.
	sdl int64
	// multiline asks SDL for a return key that inserts a newline.
	multiline bool
	// android is the exact Android InputType, flags included, so the keyboard
	// the phone shows and the one it switches to mid-session match.
	android int32
	// web is the DOM `inputMode` a mobile browser reads.
	web string
}

// Android InputType classes, variations and flags (android.text.InputType).
const (
	androidClassText     = 0x00000001
	androidClassNumber   = 0x00000002
	androidClassPhone    = 0x00000003
	androidClassDatetime = 0x00000004

	androidVariationURI             = 0x00000010
	androidVariationEmail           = 0x00000020
	androidVariationPersonName      = 0x00000060
	androidVariationPostalAddress   = 0x00000070
	androidVariationPassword        = 0x00000080
	androidVariationVisiblePassword = 0x00000090

	androidFlagNumberSigned    = 0x00001000
	androidFlagNumberDecimal   = 0x00002000
	androidFlagCapWords        = 0x00002000
	androidFlagCapSentences    = 0x00004000
	androidFlagAutoCorrect     = 0x00008000
	androidFlagAutoComplete    = 0x00010000
	androidFlagMultiLine       = 0x00020000
	androidFlagImeMultiLine    = 0x00040000
	androidTextAutoCorrected   = androidClassText | androidFlagCapSentences | androidFlagAutoCorrect | androidFlagAutoComplete
	androidNameAutoCorrected   = androidClassText | androidVariationPersonName | androidFlagCapWords | androidFlagAutoCorrect | androidFlagAutoComplete
	androidMultilineAutoSpaced = androidTextAutoCorrected | androidFlagMultiLine | androidFlagImeMultiLine

	// SDL_TextInputType values (SDL_keyboard.h).
	sdlText      = 0
	sdlTextName  = 1
	sdlTextEmail = 2
	sdlPasswordH = 4
	sdlPasswordV = 5
	sdlNumber    = 6
)

var textInputs = map[string]textInput{
	"text":            {sdl: sdlText, android: androidTextAutoCorrected},
	"multiline":       {sdl: sdlText, multiline: true, android: androidMultilineAutoSpaced},
	"number":          {sdl: sdlNumber, android: androidClassNumber | androidFlagNumberSigned | androidFlagNumberDecimal, web: "numeric"},
	"phone":           {sdl: sdlText, android: androidClassPhone, web: "tel"},
	"datetime":        {sdl: sdlText, android: androidClassDatetime},
	"emailAddress":    {sdl: sdlTextEmail, android: androidClassText | androidVariationEmail, web: "email"},
	"url":             {sdl: sdlText, android: androidClassText | androidVariationURI, web: "url"},
	"visiblePassword": {sdl: sdlPasswordV, android: androidClassText | androidVariationVisiblePassword},
	"name":            {sdl: sdlTextName, android: androidNameAutoCorrected},
	"streetAddress":   {sdl: sdlText, android: androidClassText | androidVariationPostalAddress},
	// password is what an obscured field asks for; a design does not write it.
	"password": {sdl: sdlPasswordH, android: androidClassText | androidVariationPassword},
}

// textInputFor reads a design's keyboardType, falling back to plain text so a
// value the schema let through still gets a sane keyboard.
func textInputFor(kind string) textInput {
	if t, ok := textInputs[kind]; ok {
		return t
	}
	return textInputs["text"]
}

// inputType is the Android keyboard the focused field asks for, or 0. The
// activity applies it to SDL's hidden text view: SDL only sets the keyboard when
// it shows one, so moving focus between two fields would otherwise keep the
// first field's keyboard.
var inputType atomic.Int32

func setInputType(v int32) { inputType.Store(v) }

// TextInputType reports the Android InputType the focused field asks for, 0 when
// none has focus. The generated Android entry hands it to the activity.
func TextInputType() int { return int(inputType.Load()) }
