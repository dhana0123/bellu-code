//! Exit codes (Requirement 6.1, design Property 22).

use bellu_scan_finding::Severity;

/// The process exit codes of `bellu-scan`.
#[derive(Debug, Clone, Copy, PartialEq, Eq)]
pub enum ExitCode {
    /// Completed below the `--fail-on` threshold, or no threshold.
    Success,
    /// Completed with a reported, non-suppressed Finding at or above the
    /// `--fail-on` threshold.
    FindingsAtThreshold,
    /// Usage, configuration or input error. No Engine ran.
    Usage,
    /// Internal or runtime error.
    Internal,
}

impl ExitCode {
    /// The numeric process exit code.
    pub const fn code(self) -> i32 {
        match self {
            ExitCode::Success => 0,
            ExitCode::FindingsAtThreshold => 1,
            ExitCode::Usage => 2,
            ExitCode::Internal => 3,
        }
    }
}

/// The exit code of a completed scan.
///
/// `reported` holds the severities of the reported, non-suppressed Findings.
/// Suppressed Findings and a failed vulnerability data source are not inputs:
/// they never change the code. An internal error wins over a threshold match
/// (Req 6.6).
pub fn exit_code(
    internal_error: bool,
    fail_on: Option<Severity>,
    reported: impl IntoIterator<Item = Severity>,
) -> ExitCode {
    if internal_error {
        return ExitCode::Internal;
    }
    match fail_on {
        Some(t) if reported.into_iter().any(|s| s >= t) => ExitCode::FindingsAtThreshold,
        _ => ExitCode::Success,
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn codes_are_0_to_3() {
        let all = [
            ExitCode::Success,
            ExitCode::FindingsAtThreshold,
            ExitCode::Usage,
            ExitCode::Internal,
        ];
        assert_eq!(all.map(ExitCode::code), [0, 1, 2, 3]);
    }

    #[test]
    fn no_threshold_is_always_success() {
        assert_eq!(
            exit_code(false, None, [Severity::Critical]),
            ExitCode::Success
        );
    }

    #[test]
    fn threshold_is_inclusive() {
        let t = Some(Severity::High);
        assert_eq!(exit_code(false, t, [Severity::Medium]), ExitCode::Success);
        assert_eq!(
            exit_code(false, t, [Severity::High]),
            ExitCode::FindingsAtThreshold
        );
        assert_eq!(exit_code(false, t, []), ExitCode::Success);
    }

    #[test]
    fn internal_error_beats_threshold_match() {
        assert_eq!(
            exit_code(true, Some(Severity::Low), [Severity::Critical]),
            ExitCode::Internal
        );
        assert_eq!(exit_code(true, None, []), ExitCode::Internal);
    }
}

#[cfg(test)]
mod property_tests {
    use super::*;
    use proptest::prelude::*;

    fn sev() -> impl Strategy<Value = Severity> {
        prop::sample::select(Severity::ALL.to_vec())
    }

    proptest! {
        /// **Validates: Requirements 6.1, 6.2, 6.3, 6.5, 6.6** (Property 22).
        #[test]
        fn exit_code_function(
            internal in any::<bool>(),
            fail_on in prop::option::of(sev()),
            reported in prop::collection::vec(sev(), 0..8),
        ) {
            let got = exit_code(internal, fail_on, reported.iter().copied());
            let hit = fail_on.is_some_and(|t| reported.iter().any(|s| *s >= t));
            let want = if internal {
                ExitCode::Internal
            } else if hit {
                ExitCode::FindingsAtThreshold
            } else {
                ExitCode::Success
            };
            prop_assert_eq!(got, want);
        }
    }
}
