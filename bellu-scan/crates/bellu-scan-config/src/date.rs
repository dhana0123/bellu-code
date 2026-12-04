//! Calendar dates for vulnerability ignore expiry (Requirement 5.10–5.12).

use std::fmt;
use std::time::{SystemTime, UNIX_EPOCH};

/// A proleptic Gregorian calendar date, written `YYYY-MM-DD`.
///
/// Ordering is chronological. Only years 0000–9999 can be written.
#[derive(Debug, Clone, Copy, PartialEq, Eq, PartialOrd, Ord, Hash)]
pub struct IgnoreDate {
    year: u16,
    month: u8,
    day: u8,
}

impl IgnoreDate {
    /// Returns the date when `year-month-day` exists in the calendar.
    pub fn new(year: u16, month: u8, day: u8) -> Option<Self> {
        if year > 9999 || !(1..=12).contains(&month) || day == 0 || day > days_in_month(year, month)
        {
            return None;
        }
        Some(IgnoreDate { year, month, day })
    }

    /// Parses exactly `YYYY-MM-DD` (four, two and two ASCII digits).
    pub fn parse(s: &str) -> Option<Self> {
        let b = s.as_bytes();
        if b.len() != 10 || b[4] != b'-' || b[7] != b'-' {
            return None;
        }
        let num = |r: std::ops::Range<usize>| -> Option<u16> {
            let part = &b[r];
            if !part.iter().all(u8::is_ascii_digit) {
                return None;
            }
            Some(part.iter().fold(0u16, |n, d| n * 10 + u16::from(d - b'0')))
        };
        let year = num(0..4)?;
        let month = u8::try_from(num(5..7)?).ok()?;
        let day = u8::try_from(num(8..10)?).ok()?;
        IgnoreDate::new(year, month, day)
    }

    pub fn year(self) -> u16 {
        self.year
    }

    pub fn month(self) -> u8 {
        self.month
    }

    pub fn day(self) -> u8 {
        self.day
    }

    /// The date `days` days after 1970-01-01. `None` outside 0000–9999.
    pub fn from_unix_days(days: i64) -> Option<Self> {
        // Civil-from-days conversion (Gregorian, era of 400 years).
        let z = days.checked_add(719_468)?;
        let era = z.div_euclid(146_097);
        let doe = z.rem_euclid(146_097);
        let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
        let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
        let mp = (5 * doy + 2) / 153;
        let day = doy - (153 * mp + 2) / 5 + 1;
        let month = if mp < 10 { mp + 3 } else { mp - 9 };
        let year = yoe + era * 400 + i64::from(month <= 2);
        IgnoreDate::new(
            u16::try_from(year).ok()?,
            u8::try_from(month).ok()?,
            u8::try_from(day).ok()?,
        )
    }

    /// The current UTC date from the system clock.
    ///
    /// Callers pass this to [`crate::apply_suppressions`]; the matching logic
    /// itself never reads the clock.
    pub fn today_utc() -> Self {
        let secs = match SystemTime::now().duration_since(UNIX_EPOCH) {
            Ok(d) => i64::try_from(d.as_secs()).unwrap_or(i64::MAX),
            Err(e) => -i64::try_from(e.duration().as_secs()).unwrap_or(i64::MAX),
        };
        IgnoreDate::from_unix_days(secs.div_euclid(86_400)).unwrap_or(IgnoreDate {
            year: 9999,
            month: 12,
            day: 31,
        })
    }
}

impl fmt::Display for IgnoreDate {
    fn fmt(&self, f: &mut fmt::Formatter<'_>) -> fmt::Result {
        write!(f, "{:04}-{:02}-{:02}", self.year, self.month, self.day)
    }
}

fn is_leap(year: u16) -> bool {
    (year.is_multiple_of(4) && !year.is_multiple_of(100)) || year.is_multiple_of(400)
}

fn days_in_month(year: u16, month: u8) -> u8 {
    match month {
        2 if is_leap(year) => 29,
        2 => 28,
        4 | 6 | 9 | 11 => 30,
        _ => 31,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn parses_valid_dates_only() {
        assert_eq!(
            IgnoreDate::parse("2026-01-31"),
            IgnoreDate::new(2026, 1, 31)
        );
        assert!(IgnoreDate::parse("2024-02-29").is_some(), "leap year");
        assert!(IgnoreDate::parse("2000-02-29").is_some(), "400-year leap");
        for bad in [
            "2023-02-29",
            "1900-02-29",
            "2026-13-01",
            "2026-00-10",
            "2026-04-31",
            "2026-1-01",
            "2026/01/01",
            "26-01-01",
            "2026-01-01 ",
            "+026-01-01",
            "２026-01-01",
            "",
        ] {
            assert_eq!(IgnoreDate::parse(bad), None, "{bad:?}");
        }
    }

    #[test]
    fn display_round_trips_and_orders() {
        let d = IgnoreDate::new(7, 3, 9).unwrap();
        assert_eq!(d.to_string(), "0007-03-09");
        assert_eq!(IgnoreDate::parse(&d.to_string()), Some(d));
        assert!(IgnoreDate::parse("2026-01-02") > IgnoreDate::parse("2025-12-31"));
    }

    #[test]
    fn unix_days_conversion() {
        assert_eq!(IgnoreDate::from_unix_days(0), IgnoreDate::new(1970, 1, 1));
        assert_eq!(
            IgnoreDate::from_unix_days(-1),
            IgnoreDate::new(1969, 12, 31)
        );
        assert_eq!(
            IgnoreDate::from_unix_days(19_782),
            IgnoreDate::new(2024, 2, 29)
        );
        assert_eq!(
            IgnoreDate::from_unix_days(20_454),
            IgnoreDate::new(2026, 1, 1)
        );
        assert!(IgnoreDate::today_utc() > IgnoreDate::new(2024, 1, 1).unwrap());
    }
}
