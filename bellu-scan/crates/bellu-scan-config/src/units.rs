//! Size and duration values used in the Config_File (`2MiB`, `24h`, `5s`).

use std::fmt;
use std::time::Duration;

use serde::Deserialize;
use serde::de::{self, Deserializer, Visitor};

/// A positive number of bytes.
///
/// Config text: a bare integer (bytes) or an integer followed by one of
/// `B`, `KiB`, `MiB`, `GiB` (powers of 1024) or `KB`, `MB`, `GB` (powers of
/// 1000). Units are case-sensitive, so `mb` and `Mib` are rejected rather
/// than guessed. Zero is rejected.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct ByteSize(pub u64);

const SIZE_UNITS: [(&str, u64); 7] = [
    ("GiB", 1 << 30),
    ("MiB", 1 << 20),
    ("KiB", 1 << 10),
    ("GB", 1_000_000_000),
    ("MB", 1_000_000),
    ("KB", 1_000),
    ("B", 1),
];

const SIZE_HELP: &str = "expected a positive integer with an optional unit B, KiB, MiB, GiB, KB, MB or GB (for example 2MiB)";

impl ByteSize {
    pub fn parse(text: &str) -> Result<Self, String> {
        let bad = || format!("invalid size `{text}`: {SIZE_HELP}");
        let (digits, unit) = split_number(text.trim());
        if digits.is_empty() {
            return Err(bad());
        }
        let n: u64 = digits.parse().map_err(|_| bad())?;
        let mult = if unit.is_empty() {
            1
        } else {
            SIZE_UNITS
                .iter()
                .find(|(u, _)| *u == unit)
                .map(|(_, m)| *m)
                .ok_or_else(bad)?
        };
        let bytes = n
            .checked_mul(mult)
            .ok_or_else(|| format!("invalid size `{text}`: too large"))?;
        if bytes == 0 {
            return Err(format!("invalid size `{text}`: must be greater than zero"));
        }
        Ok(ByteSize(bytes))
    }
}

impl fmt::Display for ByteSize {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        for (unit, mult) in [("GiB", 1u64 << 30), ("MiB", 1 << 20), ("KiB", 1 << 10)] {
            if self.0.is_multiple_of(mult) {
                return write!(f, "{}{unit}", self.0 / mult);
            }
        }
        write!(f, "{}B", self.0)
    }
}

impl<'de> Deserialize<'de> for ByteSize {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct V;
        impl Visitor<'_> for V {
            type Value = ByteSize;
            fn expecting(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str(SIZE_HELP)
            }
            fn visit_u64<E: de::Error>(self, v: u64) -> Result<ByteSize, E> {
                ByteSize::parse(&v.to_string()).map_err(E::custom)
            }
            fn visit_i64<E: de::Error>(self, v: i64) -> Result<ByteSize, E> {
                ByteSize::parse(&v.to_string()).map_err(E::custom)
            }
            fn visit_str<E: de::Error>(self, v: &str) -> Result<ByteSize, E> {
                ByteSize::parse(v).map_err(E::custom)
            }
        }
        deserializer.deserialize_any(V)
    }
}

/// A positive duration.
///
/// Config text: one or more `<integer><unit>` parts with units `ms`, `s`,
/// `m`, `h` (for example `5s`, `24h`, `1h30m`). A bare integer is rejected
/// because the unit would be a guess. Zero is rejected.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct ConfigDuration(pub Duration);

const DURATION_HELP: &str = "expected a positive duration made of <integer><unit> parts with unit ms, s, m or h (for example 5s, 24h, 1h30m)";

impl ConfigDuration {
    pub fn parse(text: &str) -> Result<Self, String> {
        let bad = || format!("invalid duration `{text}`: {DURATION_HELP}");
        let mut rest = text.trim();
        if rest.is_empty() {
            return Err(bad());
        }
        let mut total = Duration::ZERO;
        while !rest.is_empty() {
            let (digits, after) = split_number(rest);
            if digits.is_empty() {
                return Err(bad());
            }
            let n: u64 = digits.parse().map_err(|_| bad())?;
            let unit_len = after
                .find(|c: char| c.is_ascii_digit())
                .unwrap_or(after.len());
            let (unit, next) = after.split_at(unit_len);
            let part = match unit {
                "ms" => Some(Duration::from_millis(n)),
                "s" => Some(Duration::from_secs(n)),
                "m" => n.checked_mul(60).map(Duration::from_secs),
                "h" => n.checked_mul(3600).map(Duration::from_secs),
                _ => return Err(bad()),
            };
            total = part
                .and_then(|p| total.checked_add(p))
                .ok_or_else(|| format!("invalid duration `{text}`: too large"))?;
            rest = next;
        }
        if total.is_zero() {
            return Err(format!(
                "invalid duration `{text}`: must be greater than zero"
            ));
        }
        Ok(ConfigDuration(total))
    }
}

impl<'de> Deserialize<'de> for ConfigDuration {
    fn deserialize<D: Deserializer<'de>>(deserializer: D) -> Result<Self, D::Error> {
        struct V;
        impl Visitor<'_> for V {
            type Value = ConfigDuration;
            fn expecting(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
                f.write_str(DURATION_HELP)
            }
            fn visit_u64<E: de::Error>(self, v: u64) -> Result<ConfigDuration, E> {
                ConfigDuration::parse(&v.to_string()).map_err(E::custom)
            }
            fn visit_i64<E: de::Error>(self, v: i64) -> Result<ConfigDuration, E> {
                ConfigDuration::parse(&v.to_string()).map_err(E::custom)
            }
            fn visit_str<E: de::Error>(self, v: &str) -> Result<ConfigDuration, E> {
                ConfigDuration::parse(v).map_err(E::custom)
            }
        }
        deserializer.deserialize_any(V)
    }
}

/// Splits leading ASCII digits from the rest.
fn split_number(s: &str) -> (&str, &str) {
    let end = s.find(|c: char| !c.is_ascii_digit()).unwrap_or(s.len());
    s.split_at(end)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn sizes() {
        assert_eq!(ByteSize::parse("2MiB").unwrap().0, 2 * 1024 * 1024);
        assert_eq!(ByteSize::parse("512KiB").unwrap().0, 512 * 1024);
        assert_eq!(ByteSize::parse("1GB").unwrap().0, 1_000_000_000);
        assert_eq!(ByteSize::parse("1000").unwrap().0, 1000);
        assert_eq!(ByteSize::parse("7B").unwrap().0, 7);
        for bad in [
            "",
            "MiB",
            "2 XB",
            "2mib",
            "-1MiB",
            "1.5MiB",
            "0",
            "0MiB",
            "99999999999999999999",
        ] {
            assert!(ByteSize::parse(bad).is_err(), "{bad} should be rejected");
        }
        assert!(
            ByteSize::parse("18446744073709551615GiB")
                .unwrap_err()
                .contains("too large")
        );
        assert_eq!(ByteSize(2 << 20).to_string(), "2MiB");
        assert_eq!(ByteSize(1500).to_string(), "1500B");
    }

    #[test]
    fn durations() {
        assert_eq!(
            ConfigDuration::parse("5s").unwrap().0,
            Duration::from_secs(5)
        );
        assert_eq!(
            ConfigDuration::parse("24h").unwrap().0,
            Duration::from_secs(86_400)
        );
        assert_eq!(
            ConfigDuration::parse("1h30m").unwrap().0,
            Duration::from_secs(5400)
        );
        assert_eq!(
            ConfigDuration::parse("250ms").unwrap().0,
            Duration::from_millis(250)
        );
        for bad in ["", "5", "s", "5x", "5 s", "0s", "1.5s", "-5s", "5sec", "h1"] {
            assert!(
                ConfigDuration::parse(bad).is_err(),
                "{bad} should be rejected"
            );
        }
        assert!(
            ConfigDuration::parse("18446744073709551615h")
                .unwrap_err()
                .contains("too large")
        );
    }
}
