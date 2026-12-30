package imageref

import "errors"

type Failure struct {
	Reference string `json:"reference"`
	Platform  string `json:"platform"`
	Stage     string `json:"stage"`
	Reason    string `json:"reason"`
}

func (f Failure) Validate() error {
	if _, ok := Parse(f.Reference); !ok {
		return errors.New("invalid failure reference")
	}
	if f.Platform != "linux/arm64" && f.Platform != "linux/amd64" {
		return errors.New("invalid failure platform")
	}
	switch f.Stage {
	case "manifest", "platformManifest", "config", "token", "redirect", "validation":
	default:
		return errors.New("invalid failure stage")
	}
	switch f.Reason {
	case "not found", "access denied", "rate limited", "unreachable":
		if f.Stage == "validation" {
			return errors.New("invalid validation failure")
		}
	case "unsupported", "invalid content":
	default:
		return errors.New("invalid failure reason")
	}
	return nil
}
