# On-disk format

The exact byte layout of everything gabe-owners-db writes to disk, precise
enough to write a compatible reader in another language. Each milestone adds
the formats it introduces.

All integers are little-endian and unsigned unless stated otherwise.

## Data directory

`gabedb init <dir>` creates a database in a directory of its own. Files are
readable by their owner only (`0600`, directories `0700`).

```
<dir>/
├── control        control file
├── lock           empty; locked while a process has the database open
└── base/
    ├── 1          gabe_tables
    ├── 2          gabe_columns
    └── 16384 …    user tables, one file each
```

`lock` is created on first open. A process holds an exclusive `flock` on it
while the database is open, so a second process gets "database is in use"
instead of corrupting the files; the lock goes away when the process exits,
even if it crashes. It plays the role of PostgreSQL's `postmaster.pid`.

Every table lives in `base/<relation number>`, a file of pages. Catalog
tables have fixed numbers; user tables are numbered from 16384 up, as in
PostgreSQL, and a number is never reused.

## Control file

`control` is exactly 512 bytes, small enough to be written by one disk sector
write. It is overwritten in place and synced every time it changes, and it is
written last by `init`, so a directory without a valid control file is not a
database.

| Offset | Size | Field | Meaning |
|---|---|---|---|
| 0 | 8 | magic | ASCII `gabedb` followed by two zero bytes. |
| 8 | 4 | version | Control file format version, currently 1. |
| 12 | 4 | next relation | Number given to the next table created. |
| 16 | 4 | checksum | CRC-32C (Castagnoli) of bytes 0–15. |
| 20 | 492 | — | Zero. |

Right after `init`:

```
00000000  67 61 62 65 64 62 00 00  01 00 00 00 00 40 00 00  |gabedb.......@..|
00000010  6c 3a 3e 9c 00 00 00 00  00 00 00 00 00 00 00 00  |l:>.............|
```

The magic is `gabedb`, the version is 1, the next relation is `0x4000` =
16384, and the checksum is `0x9c3e3a6c`.

## Page

Every table and index file is a sequence of pages of 8192 bytes. Page `N`
starts at byte `N × 8192` of its file, and a file's size is always a
multiple of 8192.

A page is a *slotted page*: a header, then an array of slots growing towards
the end of the page, then free space, then the items growing from the end
towards the start. Each slot says where its item lies, so an item can be
moved inside the page without changing its slot number.

```
0        24                lower           upper           special  8192
┌────────┬──────────────────┬───────────────┬───────────────┬────────┐
│ header │ slot 0, slot 1 → │  free space   │ ← item 1, 0   │special │
└────────┴──────────────────┴───────────────┴───────────────┴────────┘
```

### Header (24 bytes)

| Offset | Size | Field | Meaning |
|---|---|---|---|
| 0 | 8 | LSN | Position in the WAL of the last change to this page. Always 0 until M5. |
| 8 | 4 | checksum | Checksum of the page. Always 0 until M5. |
| 12 | 2 | flags | Reserved, always 0. |
| 14 | 2 | lower | Offset of the first byte after the slot array. |
| 16 | 2 | upper | Offset of the first item (start of the item area). |
| 18 | 2 | special | Offset of the special area. Equal to 8192 (no special area) until M2. |
| 20 | 2 | version | Page layout version, currently 1. |
| 22 | 2 | reserved | Always 0. |

A valid page satisfies `24 ≤ lower ≤ upper ≤ special ≤ 8192` and
`(lower − 24) mod 4 = 0`. An all-zero page is not valid (its version is 0).

### Slots (4 bytes each)

The slot array starts at offset 24; the number of slots is `(lower − 24) / 4`.
Slot `i` is at offset `24 + 4 × i`.

| Offset | Size | Field | Meaning |
|---|---|---|---|
| 0 | 2 | offset | Offset of the item in the page; 0 means the slot is unused. |
| 2 | 2 | length | Length of the item in bytes; 0 if the slot is unused. |

A used slot points inside `[upper, special)` and has a length of at least 1.
Items are not aligned and may be up to `8192 − 24 − 4 = 8164` bytes long.

### Adding an item

1. The item is copied to `upper − length`, and `upper` moves down to that offset.
2. A new slot pointing to it is written at `lower`, and `lower` grows by 4.

The new item fits only if `length ≤ upper − lower − 4`.

### Example

A page with two items, `hello` and then `world!`, as printed by `hexdump -C`.
Each line shows its offset in the file, 16 bytes in hex, and the same bytes
as text (`.` for unprintable bytes).

```
00000000  00 00 00 00 00 00 00 00  00 00 00 00 00 00 20 00  |.............. .|
00000010  f5 1f 00 20 01 00 00 00  fb 1f 05 00 f5 1f 06 00  |... ............|
00000020  00 00 00 00 00 00 00 00  00 00 00 00 00 00 00 00  |................|
*
00001ff0  00 00 00 00 00 77 6f 72  6c 64 21 68 65 6c 6c 6f  |.....world!hello|
00002000
```

Integers are little-endian, so `20 00` is `0x0020` = 32 and `f5 1f` is
`0x1ff5` = 8181.

**Bytes 0–15: start of the header**

```
00000000  00 00 00 00 00 00 00 00  00 00 00 00 00 00 20 00
          └────────LSN─────────┘   └checksum┘  └flg┘└low┘
```

| Bytes | Hex | Field | Value |
|---|---|---|---|
| 0–7 | `00 00 00 00 00 00 00 00` | LSN | 0 (no WAL until M5) |
| 8–11 | `00 00 00 00` | checksum | 0 (until M5) |
| 12–13 | `00 00` | flags | 0 |
| 14–15 | `20 00` | lower | 32: the slot array ends here |

**Bytes 16–31: end of the header and the two slots**

```
00000010  f5 1f 00 20 01 00 00 00  fb 1f 05 00 f5 1f 06 00
          └upp┘ └spc┘ └ver┘ └rsv┘  └─slot 0─┘  └─slot 1─┘
                                   └offs┘└len┘ └offs┘└len┘
```

| Bytes | Hex | Field | Value |
|---|---|---|---|
| 16–17 | `f5 1f` | upper | 8181: the items start here |
| 18–19 | `00 20` | special | 8192: no special area |
| 20–21 | `01 00` | version | 1 |
| 22–23 | `00 00` | reserved | 0 |
| 24–25 | `fb 1f` | slot 0 offset | 8187 |
| 26–27 | `05 00` | slot 0 length | 5 |
| 28–29 | `f5 1f` | slot 1 offset | 8181 |
| 30–31 | `06 00` | slot 1 length | 6 |

**Bytes 32–8180: free space**

```
00000020  00 00 00 00 00 00 00 00  00 00 00 00 00 00 00 00
*
```

All zeros between `lower` (32) and `upper` (8181). `hexdump` prints `*`
instead of repeating identical lines.

**Bytes 8176–8191: the items**

```
00001ff0  00 00 00 00 00 77 6f 72  6c 64 21 68 65 6c 6c 6f
          └────free───┘  └─────world!────┘  └───hello───┘
```

| Bytes | Hex | Content |
|---|---|---|
| 8176–8180 | `00 00 00 00 00` | end of free space |
| 8181–8186 | `77 6f 72 6c 64 21` | `world!` (slot 1) |
| 8187–8191 | `68 65 6c 6c 6f` | `hello` (slot 0) |

The last line, `00002000` = 8192, is the file size: exactly one page.

**How the page got here**

| Step | Item placed at | Slot written at | lower | upper |
|---|---|---|---|---|
| empty page | — | — | 24 | 8192 |
| add `hello` (5 bytes) | 8192 − 5 = 8187 | 24 | 28 | 8187 |
| add `world!` (6 bytes) | 8187 − 6 = 8181 | 28 | 32 | 8181 |

Slots grow down from the header, items grow up from the end, and the page
is full when they meet. To read item 1, look at slot 1 (offset
`24 + 1 × 4 = 28`): offset 8181, length 6, which gives `world!`.

## Row

A table row is stored as one item of a page. Its bytes do not name the
columns or their types: the reader decodes them with the table's schema from
the catalog, the list of columns in order with their types.

```
┌──────────────┬─────────────┬──────────────────────────────────────┐
│ column count │ null bitmap │ values of the non-NULL columns       │
│   2 bytes    │ ⌈count/8⌉   │ in column order                      │
└──────────────┴─────────────┴──────────────────────────────────────┘
```

### Header

| Offset | Size | Field | Meaning |
|---|---|---|---|
| 0 | 2 | column count | Number of columns the row was written with. |
| 2 | ⌈count / 8⌉ | null bitmap | One bit per column; bit `i % 8` of byte `i / 8` is 1 if column `i` is NULL. |

### Values

Right after the bitmap come the values of the columns whose bit is 0, in
column order, with no gaps and no alignment. A NULL column takes no bytes.

| Type | Size | Encoding |
|---|---|---|
| `INT` | 8 | Signed 64-bit integer (two's complement). |
| `FLOAT` | 8 | IEEE 754 double, the 64 bits as an integer. |
| `BOOL` | 1 | 0 for false, 1 for true; any other byte is corrupt. |
| `TEXT` | 4 + length | Length in bytes, then the UTF-8 bytes. |

A row must end exactly after its last value; extra bytes mean the row is
corrupt.

### Rows and schema changes

- **Added column.** A row written before `ADD COLUMN` has a smaller column
  count. Columns past that count read as the column's default, or NULL if it
  has none. Old rows are never rewritten.
- **Dropped column.** The column stays in the schema, marked as dropped. New
  rows store it as NULL; old rows keep its value, which is decoded only to
  skip its bytes and is never returned.
- **More columns than the schema.** A row cannot have a column count larger
  than the schema, since columns are never removed from it; such a row is
  corrupt.

### Example

A table `(id INT, name TEXT)` and the row `(1, 'Ann')`, 18 bytes:

```
02 00  00  01 00 00 00 00 00 00 00  03 00 00 00  41 6e 6e
└cnt┘ └nb┘ └──────── id ─────────┘  └─ length ─┘ └─Ann──┘
```

| Bytes | Hex | Field | Value |
|---|---|---|---|
| 0–1 | `02 00` | column count | 2 |
| 2 | `00` | null bitmap | no NULLs |
| 3–10 | `01 00 00 00 00 00 00 00` | `id` | 1 |
| 11–14 | `03 00 00 00` | `name` length | 3 |
| 15–17 | `41 6e 6e` | `name` | `Ann` |

The row `(NULL, 'x')` takes 8 bytes, because `id` is not stored at all:

```
02 00  01  01 00 00 00  78
└cnt┘ └nb┘ └─ length ─┘ └x┘
```

The bitmap byte `01` has bit 0 set: column 0 (`id`) is NULL.

## Catalog tables

The schema of the database is stored in ordinary heap tables, whose rows use
the row format above. Their own schemas are fixed in the code, which is how
the database can read them before it knows anything else; `init` also writes
rows describing them, so they appear in the catalog like any other table.

### gabe_tables (`base/1`)

One row per table, catalog tables included.

| Position | Column | Type | Meaning |
|---|---|---|---|
| 1 | `relnum` | `INT` | Relation number, the name of the table's file in `base/`. |
| 2 | `name` | `TEXT` | Table name. |

### gabe_columns (`base/2`)

One row per column of every table, dropped columns included.

| Position | Column | Type | Meaning |
|---|---|---|---|
| 1 | `table_relnum` | `INT` | Relation number of the table. |
| 2 | `position` | `INT` | Position of the column in the row, from 1. |
| 3 | `name` | `TEXT` | Column name. |
| 4 | `type` | `INT` | Type as a PostgreSQL type OID: 16 `BOOL`, 20 `INT`, 25 `TEXT`, 701 `FLOAT`. |
| 5 | `not_null` | `BOOL` | Whether the column is `NOT NULL`. |
| 6 | `dropped` | `BOOL` | Whether the column was dropped. |
| 7 | `default_value` | `TEXT` | Default in its text form, or NULL if there is none. |

Every column except `default_value` is never NULL. The positions of one
table are 1, 2, … with no gaps.

### Schema changes

- `DROP TABLE` deletes the table's rows from `gabe_tables` and `gabe_columns`,
  then removes its file. Its relation number is never given out again.
- `ALTER TABLE ... ADD COLUMN` inserts a `gabe_columns` row at the next
  position; existing table rows are not touched (see "Rows and schema changes").
- `DROP COLUMN`, `RENAME COLUMN` replace the column's `gabe_columns` row: the
  old row is deleted and a new one inserted. A dropped column keeps its name and
  position, and a new column may reuse its name.
- A deleted row only marks its slot as unused (offset 0, length 0); its bytes
  stay in the page until VACUUM compacts it (M4), and the slot is not reused.
