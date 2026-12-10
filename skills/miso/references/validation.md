# Validation

Request validation framework for ensuring data integrity and providing meaningful error messages.

**Table of Contents:**
- Overview
- Basic Usage
- Validation Rules
- Combining Rules
- Custom Error Messages
- Validation Errors
- Validation Flow
- Validation Rules Reference
- Integration with misoapi

## Overview

Miso provides a declarative validation system using struct tags. Validation automatically runs before handler execution, ensuring invalid requests are rejected early with clear error messages. Declare rules on the request DTO at the API boundary — the service layer receives already-validated input.

## Basic Usage

### Validation Tags

Add `valid` tags to struct fields:

```go
type CreateUserReq struct {
    Name     string `json:"name" valid:"notEmpty:Name is required"`
    Email    string `json:"email" valid:"notEmpty:Email is required"`
    Age      int    `json:"age" valid:"positive"`
    Type     string `json:"type" valid:"member:ADMIN|USER|GUEST"`
    Bio      string `json:"bio" valid:"maxLen:500"`
}
```

### Automatic Validation

When using `AutoHandler`, validation runs automatically:

```go
// misoapi-http: POST /user
func CreateUser(inb *miso.Inbound, req CreateUserReq) (CreateUserRes, error) {
    // req is already validated - safe to use
    // Handler implementation
    return CreateUserRes{}, nil
}
```

### Manual Validation

Validate structs manually:

```go
import "github.com/curtisnewbie/miso"

func TestValidate(t *testing.T) {
    v := CreateUserReq{
        Name:  "",  // Invalid: empty
        Email: "",  // Invalid: empty
        Age:   -1,  // Invalid: not positive
    }
    err := miso.Validate(v)
    if err != nil {
        t.Fatal(err)
    }
}
```

Pass the struct value. `miso.Validate` expects a struct; a pointer panics inside reflection.

## Validation Rules

### notEmpty

Field must not be empty. For strings, blank means empty or whitespace-only (`IsBlankStr`).
Supports string, array, slice and map — other kinds are not inspected:

```go
type Req struct {
    Name   string `valid:"notEmpty"`
    Items  []int  `valid:"notEmpty"`  // Slice must not be empty
    Config map[string]string `valid:"notEmpty"`  // Map must not be empty
}
```

### notNil

Field pointer must not be nil:

```go
type Req struct {
    User *User `valid:"notNil"`
}
```

### positive

Numeric value must be > 0 (supported kinds are int types and string that can be parsed as int;
a float field is not checked):

```go
type Req struct {
    Price int    `valid:"positive"`
    Age   string `valid:"positive"`  // String must be a positive integer
}
```

### positiveOrZero

Numeric value must be >= 0 (supports int types and string that can be parsed as int):

```go
type Req struct {
    Discount int    `valid:"positiveOrZero"`
    Count    string `valid:"positiveOrZero"`  // String must be >= 0
}
```

### negative

Numeric value must be < 0 (supports int types and string that can be parsed as int):

```go
type Req struct {
    Temperature int    `valid:"negative"`
    Offset      string `valid:"negative"`  // String must be negative
}
```

### negativeOrZero

Numeric value must be <= 0 (supports int types and string that can be parsed as int):

```go
type Req struct {
    Offset int    `valid:"negativeOrZero"`
    Value  string `valid:"negativeOrZero"`  // String must be <= 0
}
```

### notZero

Field must not be zero value (supports int types and string that can be parsed as int):

```go
type Req struct {
    ID    int    `valid:"notZero"`
    Value string `valid:"notZero"`  // String must not be "0"
}
```

### maxLen

String/array/slice length must not exceed specified value:

```go
type Req struct {
    Title string `valid:"maxLen:100"`
    Tags  []string `valid:"maxLen:10"`  // Array/slice length must not exceed 10
}
```

### member

Value must be one of the specified options:

```go
type Req struct {
    Status string `valid:"member:ACTIVE|INACTIVE|PENDING"`
    Type   string `valid:"member:ENUM_ONE|ENUM_TWO|"`  // Trailing pipe allows empty string
}
```

### trim

Trim whitespace from string before validation. It mutates only a settable value: a top-level field
bound by the framework is trimmed, and so is the pointee of a `*string` anywhere. A plain `string`
inside a nested struct or slice is not trimmed, and `miso.Validate` called on a struct value trims
nothing — trim the input yourself on that path:

```go
type Req struct {
    Name string `valid:"trim,notEmpty"`  // Trim first, then check notEmpty
}
```

### validated

Recursively validate a nested struct, pointer, slice, or array. The framework's bound requests are
addressable, so array fields validate; `miso.Validate` on a struct value panics on an array field
(`slice of unaddressable array`), so prefer a slice when validating manually:

```go
type CreateUserReq struct {
    Name     string  `valid:"notEmpty"`
    Profile  *Profile `valid:"notNil,validated"`
    Items    []Item   `valid:"validated"`  // Validates each item in the slice
}

type Profile struct {
    Bio  string `valid:"maxLen:500"`
    Age  int    `valid:"positive"`
}
```

## Combining Rules

Multiple rules can be applied using comma separator:

```go
type Req struct {
    Name     string `valid:"maxLen:50,notEmpty:Name is required"`
    Email    string `valid:"notEmpty,member:user@example.com|admin@example.com"`
    Optional *Child `valid:"notNil,validated"`  // Check notNil first, then validate
}
```

Rules are validated in order. If a rule fails, subsequent rules for that field are not evaluated.

## Custom Error Messages

Only `notEmpty` and `notNil` read the text after the rule as a custom message:

```go
type Req struct {
    Name  string `valid:"notEmpty:Please provide your name"`
    Email string `valid:"notEmpty:Email address is required"`
    Age   int    `valid:"positive"`
    Bio   string `valid:"maxLen:500"`
}
```

Every other rule takes a **parameter**, not a message: `positive` takes none, `maxLen` takes the
number, `member` takes the `A|B|C` list. Appending a message to a parameterized rule breaks the
parameter — `valid:"maxLen:500:too long"` leaves `maxLen` with `500:too long`, which fails to
parse as an integer, so the length check is skipped silently. For custom text on those rules,
inspect the returned `*ValidationError` (`Field`, `Rule`) and map it yourself.

## Validation Errors

When validation fails, the handler receives an error with the first validation failure. The error message format is:

```json
{
  "errorCode": "XXXX",
  "msg": "Name must not be empty",
  "error": true,
  "data": null
}
```

The message includes the Go field name and the validation reason. For `notEmpty` and `notNil`, the custom message is used instead — and it replaces the whole message, so a nested field's parent path is not prefixed:

```go
type Req struct {
    Name string `valid:"notEmpty:Name is required"`
}
// Error message: "Name is required"
```

`miso.Validate` returns a `*miso.ValidationError` with `Field`, `Rule`, `ValidationMsg` and
`CustomValidationMsg` — type-assert to read them programmatically.

### Multiple Validation Failures

`miso.Validate` stops at the first failure: within a struct it keeps one `*ValidationError` and
returns as soon as a field fails, and inside a value it stops at that value's first failing rule.
There is no aggregate error type, so validate pieces yourself and collect the messages:

```go
var msgs []string
for i, item := range req.Items {
    if err := miso.Validate(item); err != nil {
        msgs = append(msgs, fmt.Sprintf("items[%d]: %v", i, err))
    }
}
if err := miso.Validate(req.Address); err != nil {
    msgs = append(msgs, fmt.Sprintf("address: %v", err))
}
```

Each call still reports only that value's first failure, so full per-field feedback means
hand-written checks.

## Validation Flow

1. **Request Parsing**: Request body/query/headers are parsed into struct
2. **Validation**: `valid` tags are evaluated in order
3. **First Failure**: If any validation fails, error is returned immediately
4. **Handler Execution**: If all validations pass, handler is called with validated data

## Validation Rules Reference

| Rule | Description | Parameters | Supported Types |
|------|-------------|------------|-----------------|
| `notEmpty` | Field must not be empty | Optional message | string, array, slice, map |
| `notNil` | Pointer must not be nil | Optional message | pointer, slice, map, func |
| `notZero` | Field must not be zero value | None | int types, string |
| `positive` | Value must be > 0 | None | int types, string |
| `positiveOrZero` | Value must be >= 0 | None | int types, string |
| `negative` | Value must be < 0 | None | int types, string |
| `negativeOrZero` | Value must be <= 0 | None | int types, string |
| `maxLen` | Length must not exceed value | `maxLen:N` | string, array, slice |
| `member` | Value must be in specified list | `member:A\|B\|C` | string |
| `trim` | Trim whitespace from string | None | string, *string |
| `validated` | Recursively validate nested struct | None | struct, pointer, slice, array |

## Integration with misoapi

Validation works seamlessly with `misoapi` code generation:

```go
// misoapi-http: POST /user
// misoapi-desc: Create new user with validation
func CreateUser(inb *miso.Inbound, req CreateUserReq) (CreateUserRes, error) {
    // req is automatically validated
    return CreateUserRes{}, nil
}

type CreateUserReq struct {
    Name  string `json:"name" valid:"notEmpty:Name is required"`
    Email string `json:"email" valid:"notEmpty:Email is required"`
    Age   int    `json:"age" valid:"positive"`
}
```