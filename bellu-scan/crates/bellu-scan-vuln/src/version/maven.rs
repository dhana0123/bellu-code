//! Maven version ordering in the style of `ComparableVersion`.
//!
//! Qualifier order: alpha < beta < milestone < rc < snapshot < release < sp < other text
//! < number. A zero number counts as the release marker, so `1.0` equals `1.0.0` and
//! `1.0-ga`. A `-` or a digit/letter switch starts a nested list, and trailing release
//! markers are removed from every list, so `1.0.0-rc1` equals `1.0-rc1` and
//! `2.0.0-preview` sorts below `2.0.1`.
//!
//! Maven's own rules are not a total order for odd inputs (a nested list is "above"
//! a text qualifier but "below" the release marker). Requirement 15.14 needs a total
//! order, so a nested list is placed by its first item, and always below a non-zero number.

use std::cmp::Ordering;

use super::num::Num;

#[derive(Clone, Debug, PartialEq, Eq)]
enum Item {
    // Text qualifiers: alpha=0, beta=1, milestone=2, rc=3, snapshot=4.
    Pre(u8),
    // Zero, empty text, `ga`, `final`, `release`, and an empty list.
    Null,
    Sp,
    Other(String),
    Int(Num),
    List(Vec<Item>),
}

impl Item {
    fn class(&self) -> u8 {
        match self {
            Item::Pre(_) => 0,
            Item::Null => 1,
            Item::Sp => 2,
            Item::Other(_) => 3,
            Item::Int(_) => 4,
            Item::List(_) => 5,
        }
    }

    fn is_null(&self) -> bool {
        match self {
            Item::Null => true,
            Item::List(l) => l.is_empty(),
            _ => false,
        }
    }
}

fn cmp_lists(a: &[Item], b: &[Item]) -> Ordering {
    for i in 0..a.len().max(b.len()) {
        let o = match (a.get(i), b.get(i)) {
            (Some(x), Some(Item::Null)) if is_text_or_list(x) && tail_is_positive(&b[i + 1..]) => {
                Ordering::Less
            }
            (Some(Item::Null), Some(y)) if is_text_or_list(y) && tail_is_positive(&a[i + 1..]) => {
                Ordering::Greater
            }
            (x, y) => cmp_items(x.unwrap_or(&Item::Null), y.unwrap_or(&Item::Null)),
        };
        if o != Ordering::Equal {
            return o;
        }
    }
    Ordering::Equal
}

fn is_text_or_list(i: &Item) -> bool {
    matches!(i, Item::Pre(_) | Item::Sp | Item::Other(_) | Item::List(_))
}

/// A zero or release marker that is followed by more items. Maven puts a nested list
/// or a text qualifier below it (`2.0.0-preview` < `2.0.1`). When the rest after the marker is not above
/// "nothing" (`1.0.alpha`), the list is placed by its first item instead; that keeps
/// the order transitive.
fn tail_is_positive(tail: &[Item]) -> bool {
    cmp_lists(tail, &[]) == Ordering::Greater
}

/// A list against a non-list item.
fn cmp_list_to_item(l: &[Item], x: &Item) -> Ordering {
    if matches!(x, Item::Int(_)) {
        return Ordering::Less;
    }
    // Treat the item as a one-element list so both sides use the same rules.
    cmp_lists(l, std::slice::from_ref(x))
}

fn cmp_items(a: &Item, b: &Item) -> Ordering {
    match (a, b) {
        (Item::List(x), Item::List(y)) => cmp_lists(x, y),
        (Item::List(x), other) => cmp_list_to_item(x, other),
        (other, Item::List(y)) => cmp_list_to_item(y, other).reverse(),
        (Item::Pre(x), Item::Pre(y)) => x.cmp(y),
        (Item::Other(x), Item::Other(y)) => x.cmp(y),
        (Item::Int(x), Item::Int(y)) => x.cmp(y),
        _ => a.class().cmp(&b.class()),
    }
}

#[derive(Clone, Debug, PartialEq, Eq)]
pub(crate) struct Maven {
    root: Vec<Item>,
}

/// Removes a trailing `.jreNN` or `.jdkNN` runtime suffix (digits required).
fn strip_runtime_suffix(s: &str) -> &str {
    for tag in [".jre", ".jdk"] {
        if let Some(pos) = s.rfind(tag) {
            let tail = &s[pos + tag.len()..];
            if !tail.is_empty() && tail.bytes().all(|b| b.is_ascii_digit()) {
                return &s[..pos];
            }
        }
    }
    s
}

fn item(token: &str, digit: bool, followed_by_digit: bool) -> Item {
    if digit {
        return match Num::parse(token) {
            Some(n) if !n.is_zero() => Item::Int(n),
            _ => Item::Null,
        };
    }
    match token {
        "alpha" => Item::Pre(0),
        "a" if followed_by_digit => Item::Pre(0),
        "beta" => Item::Pre(1),
        "b" if followed_by_digit => Item::Pre(1),
        "milestone" => Item::Pre(2),
        "m" if followed_by_digit => Item::Pre(2),
        "rc" | "cr" => Item::Pre(3),
        "snapshot" => Item::Pre(4),
        "" | "ga" | "final" | "release" => Item::Null,
        "sp" => Item::Sp,
        other => Item::Other(other.to_string()),
    }
}

/// Drops trailing null items, looking past nested lists.
fn normalize(list: &mut Vec<Item>) {
    let mut i = list.len();
    while i > 0 {
        i -= 1;
        if list[i].is_null() {
            list.remove(i);
        } else if !matches!(list[i], Item::List(_)) {
            break;
        }
    }
}

impl Maven {
    pub(crate) fn parse(input: &str) -> Result<Maven, String> {
        let lower = input.trim().to_ascii_lowercase();
        let s = strip_runtime_suffix(&lower);
        if !s.bytes().any(|b| b.is_ascii_alphanumeric()) {
            return Err("no alphanumeric character".to_string());
        }
        let chars: Vec<char> = s.chars().collect();
        let mut stack: Vec<Vec<Item>> = vec![Vec::new()];
        let mut cur = String::new();
        let mut cur_digit = false;
        for &c in &chars {
            if c != '.' && c != '-' {
                let d = c.is_ascii_digit();
                if !cur.is_empty() && d != cur_digit {
                    // Digit/letter switch: close the token and start a nested list.
                    push(&mut stack, &cur, cur_digit, d);
                    cur.clear();
                    stack.push(Vec::new());
                }
                cur_digit = d;
                cur.push(c);
            } else {
                push(&mut stack, &cur, cur_digit, false);
                cur.clear();
                cur_digit = false;
                if c != '.' {
                    stack.push(Vec::new());
                }
            }
        }
        push(&mut stack, &cur, cur_digit, false);
        while stack.len() > 1 {
            let mut inner = stack.pop().unwrap_or_default();
            normalize(&mut inner);
            if let Some(top) = stack.last_mut() {
                top.push(Item::List(inner));
            }
        }
        let mut root = stack.pop().unwrap_or_default();
        normalize(&mut root);
        Ok(Maven { root })
    }
}

fn push(stack: &mut [Vec<Item>], token: &str, digit: bool, next_digit: bool) {
    if let Some(top) = stack.last_mut() {
        top.push(item(token, digit, next_digit));
    }
}

impl Ord for Maven {
    fn cmp(&self, other: &Self) -> Ordering {
        cmp_lists(&self.root, &other.root)
    }
}

impl PartialOrd for Maven {
    fn partial_cmp(&self, other: &Self) -> Option<Ordering> {
        Some(self.cmp(other))
    }
}
