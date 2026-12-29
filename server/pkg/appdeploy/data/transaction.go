package data

import "errors"

var errNestedTransaction = errors.New("repository is already bound to a transaction")
