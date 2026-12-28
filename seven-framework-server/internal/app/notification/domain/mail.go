package domain

import "errors"

var (
	ErrMailTemporary = errors.New("SMTP_TEMPORARY")
	ErrMailRejected  = errors.New("SMTP_REJECTED")
	ErrMailUnknown   = errors.New("SMTP_UNKNOWN")
)
