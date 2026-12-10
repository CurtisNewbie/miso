# Database

Database operations with GORM integration in miso framework.

**Table of Contents:**
- Getting Database Instance
- Model Definition
- Automatic Audit Fields
- Recommended Default DDL Schema
- Bootstrap Database
- Best Practice: Table Name Constants
- Query Operations
- Create Operations
- Update Operations
- Delete Operations
- Transactions
- Raw SQL
- Error Handling
- Pagination
- Managed MySQL Connections

miso framework provides two database middleware packages:

- **MySQL**: `github.com/curtisnewbie/miso/middleware/mysql`
- **SQLite**: `github.com/curtisnewbie/miso/middleware/sqlite`

Both packages return `*gorm.DB` instances with the same interface, so you can use either one seamlessly.

## Getting Database Instance

```go
import (
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/sqlite"
)

// Get MySQL connection
db := mysql.GetMySQL()

// Get SQLite connection
db := sqlite.GetDB()
```

The returned `*gorm.DB` is the escape hatch, not the entry point. Write queries through `dbquery.NewQuery(rail, mysql.GetMySQL())`: it runs the statement on `rail.Context()`, logs SQL with the trace, applies the audit-field hooks, and wraps errors in `errs` — none of which a bare `GetMySQL()` call gives you.

## Model Definition

**Use `atom.Time` instead of `time.Time`** for all time fields (JSON epoch-millis, GORM-friendly scanning — see [util.md](util.md)). `atom.Time` wraps `time.Time` and works with `gorm:"autoCreateTime"` etc.

```go
import "github.com/curtisnewbie/miso/util/atom"

type User struct {
    ID        string     `json:"id" gorm:"primaryKey"`
    Name      string     `json:"name" gorm:"not null;size:100"`
    Email     string     `json:"email" gorm:"uniqueIndex;not null;size:255"`
    Age       int        `json:"age" gorm:"default:0"`
    Status    string     `json:"status" gorm:"default:active;size:20"`
    CreatedAt atom.Time  `json:"createdAt" gorm:"autoCreateTime"`
    UpdatedAt atom.Time  `json:"updatedAt" gorm:"autoUpdateTime"`
}

// Specify table name
func (User) TableName() string {
    return "users"
}
```

**Including Audit Fields:**

For automatic audit tracking, add these fields to your models:

```go
import "github.com/curtisnewbie/miso/util/atom"

type User struct {
    ID        string    `json:"id" gorm:"primaryKey"`
    Name      string    `json:"name" gorm:"not null;size:100"`
    Email     string    `json:"email" gorm:"uniqueIndex;not null;size:255"`

    CreatedBy string    `json:"createdBy" gorm:"size:100"`
    UpdatedBy string    `json:"updatedBy" gorm:"size:100"`
    TraceId   string    `json:"traceId" gorm:"size:64"`

    CreatedAt atom.Time `json:"createdAt" gorm:"autoCreateTime"`
    UpdatedAt atom.Time `json:"updatedAt" gorm:"autoUpdateTime"`
}
```

## Automatic Audit Fields

`dbquery` provides hooks to automatically set audit fields (`created_by`, `updated_by`, `trace_id`) on INSERT and UPDATE operations.

**Setup (call before miso bootstraps):**

```go
import "github.com/curtisnewbie/miso/middleware/dbquery"

func init() {
    // Enable automatic audit fields for all tables
    dbquery.PrepareCreateModelHook()
    dbquery.PrepareUpdateModelHook()
}
```

**Optional: Enable for specific tables only:**

```go
func init() {
    // Only enable for tables that have these columns
    dbquery.PrepareCreateModelHook(func(table string) bool {
        return table == "users" || table == "orders"
    })
    dbquery.PrepareUpdateModelHook(func(table string) bool {
        return table == "users" || table == "orders"
    })
}
```

**How it works:**

- `created_by`: Automatically set from `rail.Username()` on INSERT (if empty)
- `updated_by`: Automatically set from `rail.Username()` on UPDATE (if not already set)
- `trace_id`: Automatically set from `rail.TraceId()` on all INSERT/UPDATE operations

```go
// INSERT: created_by and trace_id are automatically set
if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Create(user); err != nil {
    return errs.Wrapf(err, "failed to create user")
}

// UPDATE: updated_by and trace_id are automatically set
if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Eq("id", userID).
    Set("name", "New Name").
    Update(); err != nil {
    return errs.Wrapf(err, "failed to update user")
}
```

## Recommended Default DDL Schema

Use this as the default table structure for new tables. It carries the audit columns (`trace_id`, `created_by`, `updated_by`) that work with the automatic audit field hooks above, and the `deleted` column for application-defined soft delete (see [Soft Delete](#delete-operations)).

```sql
CREATE TABLE `` (
    `id` bigint(20) unsigned NOT NULL AUTO_INCREMENT COMMENT 'primary key',

    `trace_id` varchar(32) NOT NULL DEFAULT '' COMMENT 'trace_id',
    `created_at` datetime DEFAULT CURRENT_TIMESTAMP COMMENT 'created at',
    `created_by` varchar(255) NOT NULL DEFAULT '' COMMENT 'created by',
    `updated_at` datetime DEFAULT CURRENT_TIMESTAMP ON UPDATE CURRENT_TIMESTAMP COMMENT 'updated at',
    `updated_by` varchar(255) NOT NULL DEFAULT '' COMMENT 'updated by',
    `deleted` tinyint(1) NOT NULL DEFAULT 0 COMMENT 'record deleted',
    PRIMARY KEY (`id`)
) ENGINE=InnoDB DEFAULT CHARSET=utf8mb4 COMMENT='';
```

Fill in the table name, add business columns after the base columns, and set `COMMENT` on the table.

## Bootstrap Database

The database middleware packages automatically bootstrap when configured. No manual initialization is required.

### MySQL Configuration

```yaml
mysql:
  enabled: true
  user: root
  password: secret
  database: mydb
  host: localhost
  port: 3306
```

For complete configuration options, see [config.md](https://github.com/CurtisNewbie/miso/blob/main/doc/config.md).

### SQLite Configuration

```yaml
sqlite:
  file: /path/to/database.db
```

For complete configuration options, see [config.md](https://github.com/CurtisNewbie/miso/blob/main/doc/config.md).

### Custom Bootstrap Callback

If you need to perform database operations during bootstrap:

```go
import (
    "github.com/curtisnewbie/miso/errs"
    "github.com/curtisnewbie/miso/middleware/mysql"
    "gorm.io/gorm"
)

func init() {
    mysql.AddMySQLBootstrapCallback(func(rail miso.Rail, db *gorm.DB) error {
        // Seed initial data
        if db.Where("name = ?", "admin").First(&User{}).Error == gorm.ErrRecordNotFound {
            admin := User{Name: "admin", Email: "admin@example.com"}
            if err := db.Create(&admin).Error; err != nil {
                return errs.Wrapf(err, "failed to seed admin user")
            }
        }

        return nil
    })
}
```

## Best Practice: Table Name Constants

Define each table name as a constant and reuse it for every query against that table — in `.Table(...)`, raw SQL, and the audit hook table filters. Scattered string literals invite typos that surface only at runtime, and renaming a table later forces a hunt through every query.

```go
const (
    TableUser   = "users"
    TableOrder  = "orders"
    TableProfile = "profiles"
)
```

Use the constants consistently across queries:

```go
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table(TableUser).
    Where("id = ?", userID).
    Scan(&user)

dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table(TableOrder).
    Where("user_id = ?", userID).
    Scan(&orders)
```

The same constants work in the audit hook table filters:

```go
dbquery.PrepareCreateModelHook(func(table string) bool {
    return table == TableUser || table == TableOrder
})
```

## Query Operations

### Find All

```go
import (
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
)

var users []User
if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).Table("users").Scan(&users); err != nil {
    return errs.Wrapf(err, "failed to fetch users")
}
```

### Find by ID

```go
var user User
_, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("id = ?", userID).
    Scan(&user)

if err != nil {
    if errs.IsNoneErr(err) {
        return errs.NewErrfCode("USER_NOT_FOUND", "User does not exist")
    }
    return errs.Wrapf(err, "failed to fetch user")
}
```

### Find by Conditions

```go
var users []User
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("status = ?", "active").
    Scan(&users)

var user User
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("email = ?", "user@example.com").
    Scan(&user)
```

### Complex Queries

```go
var users []User
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("age >= ?", 18).
    Where("status IN ?", []string{"active", "pending"}).
    OrderDesc("created_at").
    Limit(10).
    Offset(0).
    Scan(&users)
```

### Query with OR

```go
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("name = ?", "John").
    Or("email = ?", "john@example.com").
    Scan(&user)
```

### Query with Not

```go
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Not("status = ?", "deleted").
    Scan(&users)
```

## Create Operations

### Create Single Record

```go
import (
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
    "github.com/curtisnewbie/miso/errs"
)

user := User{
    ID:    uuid.New().String(),
    Name:  "John Doe",
    Email: "john@example.com",
    Age:   30,
}

if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).Table("users").Create(&user); err != nil {
    return errs.Wrapf(err, "failed to create user")
}
```

### Create Multiple Records

```go
users := []User{
    {ID: uuid.New().String(), Name: "John", Email: "john@example.com"},
    {ID: uuid.New().String(), Name: "Jane", Email: "jane@example.com"},
}

if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).Table("users").Create(&users); err != nil {
    return errs.Wrapf(err, "failed to create users")
}
```

## Update Operations

`Set` accumulates SET columns and `Update()` executes them, returning rows affected. `UpdateAny()` is the error-only variant. With no `Set`/`SetCols` call, `Update()` returns `(0, nil)` and runs nothing.

### Update Single Field

```go
if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("id = ?", userID).
    Set("email", "new@example.com").
    Update(); err != nil {
    return errs.Wrapf(err, "failed to update user email")
}
```

### Update Multiple Fields

```go
if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("id = ?", userID).
    Set("name", "John Updated").
    Set("email", "john.updated@example.com").
    Update(); err != nil {
    return errs.Wrapf(err, "failed to update user")
}
```

### Update with Conditions

```go
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Eq("status", "active").
    Set("last_login", atom.Now()).
    Update()
```

### Updates from Struct

`SetCols` maps struct fields to columns, but always name the columns — an unnamed partial struct writes every field (see below). Field names or `gorm:"column"` aliases both match.

```go
type UpdateUserReq struct {
    Name  string `json:"name"`
    Email string `json:"email"`
}

updates := UpdateUserReq{Name: "New Name", Email: "new@example.com"}
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("id = ?", userID).
    SetCols(updates, "name", "email").
    UpdateAny()
```

### SetCols Updates

`SetCols` emits a SET column for every field of the value it is given, zero values included. A partial entity struct therefore writes the zero value over every column you did not set.

```go
// Wrong — also sends id=0, gallery_no='', user_no='', create_by='', is_del=false
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("gallery").
    Where("gallery_no = ?", galleryNo).
    SetCols(Gallery{Name: name, UpdateBy: user.Username}).
    UpdateAny()

// Right — name the columns, or Set each one
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("gallery").
    Where("gallery_no = ?", galleryNo).
    SetCols(Gallery{Name: name, UpdateBy: user.Username}, "name", "update_by").
    UpdateAny()
```

The zero primary key is what surfaces first: MySQL tries to store `id = 0` on the matched row and rejects the statement with `Error 1062: Duplicate entry '0' for key 'PRIMARY'`, since another row already holds that key. Without the collision the row itself would be blanked.

`SetColsIgnoreEmpty` does not make the partial struct safe. Its skip logic covers empty strings and nil pointers only, so an `int64` primary key still goes out as 0 and a `bool` as false.

## Delete Operations

### Soft Delete

Soft delete is **strongly recommended** over hard delete in most scenarios (99% of cases). Your application should define how soft delete is achieved, typically by adding fields like `deleted` (bool) or `deleted_at` (timestamp) to your tables.

```go
import (
    "github.com/curtisnewbie/miso/util/atom"
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
)

// Define your model with soft delete field
type User struct {
    ID        string     `json:"id" gorm:"primaryKey"`
    Name      string     `json:"name"`
    DeletedAt *atom.Time `json:"deletedAt"` // soft delete marker (application-defined)
    Deleted   bool       `json:"deleted"`   // alternative soft delete marker
}

// Soft delete by setting both deleted_at and deleted
if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("id = ?", userID).
    Set("deleted_at", atom.Now()).
    Set("deleted", true).
    Update(); err != nil {
    return errs.Wrapf(err, "failed to soft delete user")
}

// When querying, exclude soft-deleted records
var users []User
if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    IsNull("deleted_at").
    Ne("deleted", true).
    Scan(&users); err != nil {
    return errs.Wrapf(err, "failed to fetch users")
}
```

### Hard Delete

Hard delete permanently removes records from the database. Use with caution as it cannot be undone. Only use hard delete for temporary data, cache entries, or when explicitly required by compliance/policy.

```go
// Hard delete (actually remove from database)
if _, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("id = ?", userID).
    Delete(); err != nil {
    return errs.Wrapf(err, "failed to hard delete user")
}
```

## Transactions

```go
import (
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
    "github.com/curtisnewbie/miso/errs"
)

err := dbquery.RunTransaction(rail, mysql.GetMySQL(), func(qry func() *dbquery.Query) error {
    // Transaction operations
    if _, err := qry().Table("users").Create(&user); err != nil {
        return err
    }

    if _, err := qry().Table("profiles").Create(&profile); err != nil {
        return err
    }

    return nil
})

if err != nil {
    return errs.Wrapf(err, "transaction failed")
}
```

`RunTransaction` hands the callback a getter: each `qry()` call returns a `*dbquery.Query` bound to the
transaction's connection, and the transaction commits when the callback returns nil.

### Manual Transaction

`dbquery.Query` has no `Begin`/`Commit`/`Rollback`. Take the `*gorm.DB` handle yourself and pass it
into `NewQuery` for each statement:

```go
import (
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
    "github.com/curtisnewbie/miso/errs"
)

tx := mysql.GetMySQL().Begin()
if tx.Error != nil {
    return errs.Wrapf(tx.Error, "failed to begin transaction")
}

if _, err := dbquery.NewQuery(rail, tx).Table("users").Create(&user); err != nil {
    tx.Rollback()
    return errs.Wrapf(err, "failed to create user")
}

if _, err := dbquery.NewQuery(rail, tx).Table("profiles").Create(&profile); err != nil {
    tx.Rollback()
    return errs.Wrapf(err, "failed to create profile")
}

if err := tx.Commit().Error; err != nil {
    return errs.Wrapf(err, "failed to commit transaction")
}
```

## Raw SQL

Reach for `Raw` only when the builder cannot express the query — multi-table joins, window functions, subqueries. Build the rest with `Table`/`Eq`/`In`/`Where` first; `Raw` is still chained onto `dbquery.NewQuery` so the rail context, SQL logging, and error wrapping apply.

```go
import (
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
)

var users []User
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Raw("SELECT * FROM users WHERE age > ?", 18).
    Scan(&users)

var count int64
dbquery.NewQuery(rail, mysql.GetMySQL()).
    Raw("SELECT COUNT(*) FROM users").
    Scan(&count)
```

### Execute Raw SQL

`Raw` only stages the statement; add a finisher to run it. Use `ExecSQL` for DML that returns no
rows:

```go
err := dbquery.ExecSQL(rail, mysql.GetMySQL(),
    "UPDATE users SET status = ? WHERE id = ?", "active", userID)
```

`Raw(...)` followed by `Scan(...)` runs a query and fills a destination; `Raw` alone executes
nothing.

## Error Handling

```go
import (
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
)

var user User
_, err := dbquery.NewQuery(rail, mysql.GetMySQL()).
    Table("users").
    Where("id = ?", userID).
    Scan(&user)

if err != nil {
    if errs.IsNoneErr(err) {
        return errs.NewErrfCode("USER_NOT_FOUND", "User does not exist")
    }
    return errs.Wrapf(err, "database query failed")
}
```

## Pagination

```go
import (
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
)

type ListUsersReq struct {
    miso.Paging `json:",inline"`
    Name        string `json:"name"`
    Status      string `json:"status"`
}

type ListUsersRes struct {
    ID    string `json:"id"`
    Name  string `json:"name"`
    Email string `json:"email"`
}

func ListUsers(rail miso.Rail, req ListUsersReq) (miso.PageRes[ListUsersRes], error) {
    return dbquery.NewPagedQuery[ListUsersRes](mysql.GetMySQL()).
        WithBaseQuery(func(q *dbquery.Query) *dbquery.Query {
            return q.Table("users").
                LikeIf(req.Name != "", "name", req.Name).
                EqIf(req.Status != "", "status", req.Status)
        }).
        WithSelectQuery(func(q *dbquery.Query) *dbquery.Query {
            return q.Select("id,name,email").OrderDesc("created_at")
        }).
        Scan(rail, req.Paging)
}
```

`Scan` runs the count and the page query **concurrently, on two pooled connections** — one goroutine
per query (`async.Run`). It must not be handed a transaction handle: the `*gorm.DB` inside a
`dbquery.RunTransaction` callback, or any `db.Begin()` handle, carries one connection, so whichever
query loses the buffer fails intermittently with `busy buffer` — or with `commands out of sync. Did
you run multiple statements at once?` when the packets desync. To keep the count and the page in one
transaction, so they agree, run them one after the other on that handle: `Count()` for the total,
then `Offset`/`Limit` + `Scan` for the rows.

### IterateAllByOffset

For large datasets, use `IterateAllByOffset1` or `IterateAllByOffset2` to iterate through records efficiently.

**Why not `LIMIT/OFFSET`?**

`LIMIT/OFFSET` becomes inefficient and unreliable with large datasets:

**Performance issue:**
- MySQL must scan and skip `OFFSET` rows, causing performance degradation as pagination depth increases
- Example: `LIMIT 100 OFFSET 1000000` scans 1,010,000 rows but returns only 100

**Data consistency issue:**
- If the dataset is modified during iteration (inserts/deletes), `LIMIT/OFFSET` causes duplicates or missed records
- Example: Deleting rows before current offset causes later queries to return different rows
- Example: Inserting rows at the beginning causes some records to be skipped
- **Critical:** When modifying data during iteration, records may not update properly and `LIMIT/OFFSET` can query the same records repeatedly
  - Scenario: Query `WHERE status = 'pending'` with `LIMIT 100 OFFSET 0`, process first 100 records and update to `status = 'processed'`
  - Next query `LIMIT 100 OFFSET 100`: If some records didn't update or new pending records were inserted, this query may return previously processed records
  - Result: Same records get processed multiple times, causing data corruption

**How `IterateAllByOffset` works:**

Uses indexed `WHERE column > last_value` instead:
- Leverages index on offset columns, performance remains constant regardless of pagination depth
- Tracks the last seen value from each page and uses it as filter for the next
- Safe from insertions/deletions as long as offset column values remain stable
- **Best practice:** Use immutable columns as offset columns (e.g., auto-increment ID)

**Single Offset Column:**

```go
import (
    "github.com/curtisnewbie/miso/util/atom"
    "github.com/curtisnewbie/miso/middleware/mysql"
    "github.com/curtisnewbie/miso/middleware/dbquery"
)

type Record struct {
    RecTime atom.Time `json:"rec_time"`
    RecId   string    `json:"rec_id"`
    Data    string    `json:"data"`
}

func ListRecords(rail miso.Rail, forEachPage func(v []Record) error) error {
    return dbquery.IterateAllByOffset1(rail, mysql.GetMySQL(), dbquery.IterateByOffset1Param[Record, atom.Time]{
        OffsetCol: "rec_time",
        Limit:     100,
        BuildQuery: func(rail miso.Rail, q *dbquery.Query) *dbquery.Query {
            return q.Table("my_table").
                Eq("status", "active").
                SelectCols(Record{})
        },
        ForEachPage: func(p []Record) (stop bool, err error) {
            return false, forEachPage(p)
        },
        GetOffset: func(v Record) atom.Time {
            return v.RecTime
        },
    })
}
```

**Two Offset Columns:**

```go
func ListRecords(rail miso.Rail, forEachPage func(v []Record) error) error {
    return dbquery.IterateAllByOffset2(rail, mysql.GetMySQL(), dbquery.IterateByOffset2Param[Record, atom.Time, string]{
        OffsetCol1: "rec_time",
        OffsetCol2: "rec_id",
        Limit:      100,
        BuildQuery: func(rail miso.Rail, q *dbquery.Query) *dbquery.Query {
            return q.Table("my_table").
                Eq("status", "active").
                SelectCols(Record{})
        },
        ForEachPage: func(p []Record) (stop bool, err error) {
            return false, forEachPage(p)
        },
        GetOffset: func(v Record) (atom.Time, string) {
            return v.RecTime, v.RecId
        },
    })
}
```

`IterateAllByOffset2` resumes from the composite cursor `col1 > last1 OR (col1 = last1 AND col2 > last2)`,
matching the `col1, col2` ordering. It reads both values from the last row of each page, so `col2` need
not increase as `col1` advances; the pair only has to be unique. Page on one unique column instead when
`(col1, col2)` is not unique.

## Managed MySQL Connections

You can configure multiple MySQL connections:

```yaml
mysql:
  enabled: true
  user: root
  password: secret
  database: main_db
  host: localhost
  port: 3306
  managed:
    read-replica:
      host: replica.example.com
      user: readonly
      password: secret
      database: main_db
      port: 3306
    analytics:
      host: analytics.example.com
      user: analyst
      password: secret
      database: analytics_db
      port: 3306
```

```go
import "github.com/curtisnewbie/miso/middleware/mysql"

// Get primary connection
db := mysql.GetMySQL()

// Get managed connection
replicaDB := mysql.GetManaged("read-replica")
analyticsDB := mysql.GetManaged("analytics")
```