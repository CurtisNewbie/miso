# Error Handling

Comprehensive error handling patterns using the `errs` package and Rail logging.

## Creating Errors

### Error Creation Rules

Prefer the `errs` package for returned errors — never use `fmt.Errorf`. The `errs` package provides stack traces, error codes, and structured internal messages that `fmt.Errorf` cannot. `errors.New` is fine for plain static errors.

| Rule | Prefer | Avoid |
|------|--------|-------|
| Create new error | `errs.NewErrf("...")` | `fmt.Errorf("...")` |
| Create error with code | `errs.NewErrfCode("CODE", "...")` | `fmt.Errorf("[CODE] ...")` |
| Wrap existing error | `errs.Wrapf(err, "...")` | `fmt.Errorf("...: %w", err)` |
| Wrap with formatted message | `errs.Wrapf(err, "...: %s", arg)` | `fmt.Errorf("...: %w", err)` |

**Why:**

- `errs.NewErrf` captures a full stack trace automatically — `fmt.Errorf` does not
- `errs.NewErrfCode` attaches a machine-readable error code for API responses and client handling
- `errs.Wrapf` preserves the original error's stack trace and adds context (plain `errs.Wrap(err)` wraps without adding a message)
- The framework auto-converts `MisoErr` types to structured JSON responses, but `fmt.Errorf` produces opaque strings

### Simple Error

```go
import "github.com/curtisnewbie/miso/errs"

err := errs.NewErrf("operation failed")
```

### Error with Code

```go
err := errs.NewErrfCode("USER_NOT_FOUND", "User does not exist")
```

### Define Error with Code Constant

```go
const (
    FileNotFound  = "FILE_NOT_FOUND"
    FileDeleted   = "FILE_DELETED"
)

var (
    ErrFileNotFound = errs.NewErrfCode(FileNotFound, "File is not found")
    ErrFileDeleted  = errs.NewErrfCode(FileDeleted, "File is deleted")
)

// Use the error
if !exists {
    return ErrFileNotFound.New()
}
```

**Why use `.New()`?**

`.New()` creates a new error instance with a fresh stack trace pointing to the actual error location. Without `.New()`, the stack trace would point to where the error variable was defined, making debugging difficult.

```go
var ErrFileNotFound = errs.NewErrfCode(FileNotFound, "File is not found")

// Direct return - stack trace points to ErrFileNotFound definition
return ErrFileNotFound  // ❌ Wrong stack trace location

// Using .New() - stack trace points to the actual error site
return ErrFileNotFound.New()  // ✅ Correct stack trace location
```

### Error with Internal Message

```go
err := errs.NewErrf("operation failed").
    WithInternalMsg("detailed debug information for developers")
```

### Error with Code and Internal Message

```go
err := errs.NewErrfCode("DB_ERROR", "Database operation failed").
    WithInternalMsg("query failed: SELECT * FROM users WHERE id = ?, err: connection timeout")
```

## Wrapping Errors

### Wrap Existing Error

```go
return errs.Wrapf(err, "failed to process request")
```

### Wrap with Formatted Message

```go
return errs.Wrapf(err, "failed to load user: %s", userID)
```

### Wrap with Internal Message

```go
err := errs.Wrapf(dbErr, "database query failed")
if me, ok := err.(*errs.MisoErr); ok {
    me.WithInternalMsg("query: SELECT * FROM users WHERE id = ?, args: [123]")
}
```

## Error Methods

```go
// Message returned to client
msg := err.Msg()

// Internal debug message (server-only)
internalMsg := err.InternalMsg()

// Error code string
code := err.Code()

// Stack trace
stackTrace := err.StackTrace()

// Convert to standard error
stdErr := err.Error()
```

## Logging Errors with Rail

`rail.Errorf`/`rail.Warnf` automatically append the wrapped error's stack trace when the error is a `*errs.MisoErr` — no manual `StackTrace()` handling needed:

```go
// The MisoErr stack trace is included in the log automatically
rail.Errorf("Failed to process request, %v", err)
rail.Warnf("Failed to load user, %v", err)

// Single-error variants (Error/Warn) also append the stack
rail.Error(err)
rail.Warn(err)
```

## Checking Errors

### Check for None/Not Found Error

```go
if errs.IsNoneErr(err) {
    // Handle not found case
    return nil
}
```

### Check for Specific Errors

```go
if errs.IsAny(e, fstore.ErrFileNotFound, fstore.ErrFileDeleted) {
    return "", errs.NewErrf("File not found or deleted")
}
```

### Check for Standard Error Types

```go
import "errors"

if errors.Is(err, gorm.ErrRecordNotFound) {
    return errs.NewErrfCode("USER_NOT_FOUND", "User does not exist")
}
```

## Error Response Format

Framework automatically converts `MisoErr` to JSON responses:

```json
{
  "errorCode": "USER_NOT_FOUND",
  "msg": "User does not exist",
  "error": true,
  "data": null
}
```

### Success Response

```json
{
  "errorCode": "",
  "msg": "ok",
  "error": false,
  "data": {
    "userId": "123",
    "name": "John"
  }
}
```

## Validation

Declare rules with `valid` struct tags (`validation` is the deprecated tag). The server validates
inbound requests automatically when `server.validate.request.enabled=true` (default);
`miso.Validate(req)` validates manually and returns a `*miso.ValidationError`. Rules, messages,
and recursive validation live in [validation.md](validation.md).

## Error Code Conventions

Use descriptive error codes:

```go
const (
    ErrCodeSuccess            = "SUCCESS"
    ErrCodeValidationFailed   = "VALIDATION_ERROR"
    ErrCodeUnauthorized       = "UNAUTHORIZED"
    ErrCodeForbidden          = "PERMISSION_DENIED"
    ErrCodeNotFound           = "NOT_FOUND"
    ErrCodeConflict           = "CONFLICT"
    ErrCodeInternalError      = "INTERNAL_ERROR"
    ErrCodeExternalAPIError   = "EXTERNAL_API_ERROR"
    ErrCodeDatabaseError      = "DATABASE_ERROR"
)
```