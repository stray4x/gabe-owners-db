# On-disk format

The exact byte layout of everything gabe-owners-db writes to disk, precise
enough to write a compatible reader in another language. Each milestone adds
the formats it introduces.

All integers are little-endian and unsigned unless stated otherwise.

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
