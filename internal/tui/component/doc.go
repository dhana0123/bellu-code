// Package component holds the component tests of the terminal UI: the real
// views, root model and effect handlers driven through app.NewHeadless on a
// fake clock, talking to a fake Core over HTTP through the real api.Client.
//
// Component test map (design test layer 2). Examples that other packages
// already cover are listed here instead of repeated:
//
//   - Launch notices: cmd/bellu TestTUIUnknownModelAndAgentGiveNoticesAndKeepSelection;
//     the --prompt seed is TestPromptOptionSeedsHomeComposerWithoutSending here.
//   - Home failure paths: views/home TestEmptyAndErrorStatesWithRetry,
//     TestFailureKeepsTextShowsErrorAndRetryReusesSession.
//   - Composer failures (rejected prompt, failed upload, editor failures, full
//     queue), popups, paste, drafts, editor: composer_test.go.
//   - Model and effort flows: cycling_test.go, views/dialogs model tests and
//     TestProp21ModelDialogGroupingFilteringAndEfforts (Property 21).
//   - Permission and question flows: views/session TestSessionPermissionPromptReplies,
//     TestSessionPermissionPromptShowsEditDiff, TestSessionQuestionPromptAnswers;
//     views/dialogs approvals_test.go.
//   - Session actions: views/session TestSessionNewRenameDeleteFork,
//     TestSessionRenameCoreFailureKeepsInput, TestSessionForkFromMessageAndMessageActions,
//     TestSessionCompactProgressAndResultRows, TestSessionExportWritesFileAndNoPartialOnFailure,
//     TestSessionUndoRedoAndRestore, TestSessionInterruptDoublePress.
//   - Panels: views/panels panels_test.go and app panel_effects_test.go.
//   - Pages and settings: views/pages pages_test.go (TestFailedLoadNamesPageAndRetrySucceeds,
//     TestSettingsWriteShowsCoreValueAndValidationError, TestConfigReloadAppliesToOpenSettings).
//   - Status dialog: app dialog_effects_test.go (TestStatusDialogTimesOutPerSection) and
//     views/dialogs TestStatusDialogKeepsLoadedSectionsWhenOneFails.
//   - Notifications and toasts: notify_test.go, views/session TestSessionToastsAndUpdateBanner,
//     cmd/bellu TestTUIRunnerRaisesTerminalNotifications.
package component
