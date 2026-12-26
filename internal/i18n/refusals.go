// SPDX-License-Identifier: BUSL-1.1

package i18n

import (
	"embed"

	"golang.org/x/text/language"
)

// Refusal names a reason why the API refuses a request. Every one has a message and a hint
// in each refusals.json. The API sends the code and its values beside the English text, and
// the page words it in its own language.
type Refusal string

// The refusals a person can meet.
const (
	RefusedAddressNotIpv4             Refusal = "address_not_ipv4"
	RefusedAddressOfNetwork           Refusal = "address_of_network"
	RefusedAddressOwn                 Refusal = "address_own"
	RefusedAPIAccessUnusable          Refusal = "api_access_unusable"
	RefusedApprovalByCommand          Refusal = "approval_by_command"
	RefusedApprovalHelperOff          Refusal = "approval_helper_off"
	RefusedApprovalNotRecorded        Refusal = "approval_not_recorded"
	RefusedApprovalsUnreadable        Refusal = "approvals_unreadable"
	RefusedApprovalsUntrusted         Refusal = "approvals_untrusted"
	RefusedApprovalsUntrustedWindows  Refusal = "approvals_untrusted_windows"
	RefusedCampaignDeviceChanged      Refusal = "campaign_device_changed"
	RefusedCampaignDeviceMissing      Refusal = "campaign_device_missing"
	RefusedCampaignDeviceTwice        Refusal = "campaign_device_twice"
	RefusedCampaignInUse              Refusal = "campaign_in_use"
	RefusedCampaignMissing            Refusal = "campaign_missing"
	RefusedCampaignNoDevice           Refusal = "campaign_no_device"
	RefusedCampaignNotEnded           Refusal = "campaign_not_ended"
	RefusedCampaignOutlivesAccess     Refusal = "campaign_outlives_access"
	RefusedCampaignOver               Refusal = "campaign_over"
	RefusedCampaignPlanLarge          Refusal = "campaign_plan_large"
	RefusedCampaignReflector          Refusal = "campaign_reflector"
	RefusedCampaignRunning            Refusal = "campaign_running"
	RefusedCampaignStartTime          Refusal = "campaign_start_time"
	RefusedCampaignUnpaired           Refusal = "campaign_unpaired"
	RefusedCampaignsFull              Refusal = "campaigns_full"
	RefusedDeviceAddress              Refusal = "device_address"
	RefusedDeviceAddressTaken         Refusal = "device_address_taken"
	RefusedDeviceIpv6                 Refusal = "device_ipv6"
	RefusedDeviceMissing              Refusal = "device_missing"
	RefusedDeviceName                 Refusal = "device_name"
	RefusedDeviceNameTaken            Refusal = "device_name_taken"
	RefusedDevicePort                 Refusal = "device_port"
	RefusedDevicesDenied              Refusal = "devices_denied"
	RefusedDevicesFull                Refusal = "devices_full"
	RefusedDevicesUnusable            Refusal = "devices_unusable"
	RefusedExpiryPast                 Refusal = "expiry_past"
	RefusedExpiryTooLate              Refusal = "expiry_too_late"
	RefusedFarEndGoesOn               Refusal = "far_end_goes_on"
	RefusedInterfaceMissing           Refusal = "interface_missing"
	RefusedInterfaceNotApproved       Refusal = "interface_not_approved"
	RefusedMFAAlreadyOn               Refusal = "mfa_already_on"
	RefusedMFACodeWrong               Refusal = "mfa_code_wrong"
	RefusedMFANoAccount               Refusal = "mfa_no_account"
	RefusedMFANotStarted              Refusal = "mfa_not_started"
	RefusedNoDataplane                Refusal = "no_dataplane"
	RefusedNoNewerRelease             Refusal = "no_newer_release"
	RefusedNoPasskey                  Refusal = "no_passkey"
	RefusedNoRollbackPoint            Refusal = "no_rollback_point"
	RefusedNoSession                  Refusal = "no_session"
	RefusedPairingCodeDamaged         Refusal = "pairing_code_damaged"
	RefusedPairingCodeFailed          Refusal = "pairing_code_failed"
	RefusedPairingCodeOther           Refusal = "pairing_code_other"
	RefusedPairingHost                Refusal = "pairing_host"
	RefusedPairingHostUnreachable     Refusal = "pairing_host_unreachable"
	RefusedPairingNotOff              Refusal = "pairing_not_off"
	RefusedPairingNotOn               Refusal = "pairing_not_on"
	RefusedPairingRate                Refusal = "pairing_rate"
	RefusedPairingTaken               Refusal = "pairing_taken"
	RefusedPairingTakenUnnamed        Refusal = "pairing_taken_unnamed"
	RefusedPairingUnreadable          Refusal = "pairing_unreadable"
	RefusedPasskeyMissing             Refusal = "passkey_missing"
	RefusedPasskeyName                Refusal = "passkey_name"
	RefusedPasskeyRefused             Refusal = "passkey_refused"
	RefusedPasskeyRequestExpired      Refusal = "passkey_request_expired"
	RefusedPasskeyResponse            Refusal = "passkey_response"
	RefusedPasskeysUnavailable        Refusal = "passkeys_unavailable"
	RefusedPasswordBreached           Refusal = "password_breached"
	RefusedPasswordBrowserOnly        Refusal = "password_browser_only"
	RefusedPasswordChangedMeanwhile   Refusal = "password_changed_meanwhile"
	RefusedPasswordLong               Refusal = "password_long"
	RefusedPasswordShort              Refusal = "password_short"
	RefusedPasswordTokensStuck        Refusal = "password_tokens_stuck"
	RefusedPasswordUnchanged          Refusal = "password_unchanged"
	RefusedPasswordWeak               Refusal = "password_weak"
	RefusedPeerNotPaired              Refusal = "peer_not_paired"
	RefusedPeerNotSaved               Refusal = "peer_not_saved"
	RefusedProbeLate                  Refusal = "probe_late"
	RefusedRecoveryBusy               Refusal = "recovery_busy"
	RefusedRecoveryPasskeyRefused     Refusal = "recovery_passkey_refused"
	RefusedRecoveryProofExpired       Refusal = "recovery_proof_expired"
	RefusedRecoveryToken              Refusal = "recovery_token"
	RefusedReleaseNotesUnreachable    Refusal = "release_notes_unreachable"
	RefusedRollbackPointChanged       Refusal = "rollback_point_changed"
	RefusedRollbackReflector          Refusal = "rollback_reflector"
	RefusedRollbackRun                Refusal = "rollback_run"
	RefusedRunInProgress              Refusal = "run_in_progress"
	RefusedSessionEnded               Refusal = "session_ended"
	RefusedSessionRenewed             Refusal = "session_renewed"
	RefusedSetupCodeExpired           Refusal = "setup_code_expired"
	RefusedSetupCodeExpiredPowershell Refusal = "setup_code_expired_powershell"
	RefusedSetupCodeExpiredUnnamed    Refusal = "setup_code_expired_unnamed"
	RefusedSetupCodeUnwritten         Refusal = "setup_code_unwritten"
	RefusedSetupCodeWrong             Refusal = "setup_code_wrong"
	RefusedSetupCodeWrongPowershell   Refusal = "setup_code_wrong_powershell"
	RefusedSetupCodeWrongUnnamed      Refusal = "setup_code_wrong_unnamed"
	RefusedSetupDone                  Refusal = "setup_done"
	RefusedSetupUpdates               Refusal = "setup_updates"
	RefusedSetupUsername              Refusal = "setup_username"
	RefusedSignInBusy                 Refusal = "sign_in_busy"
	RefusedSignInCodeWrong            Refusal = "sign_in_code_wrong"
	RefusedSignInExpired              Refusal = "sign_in_expired"
	RefusedSignInRefused              Refusal = "sign_in_refused"
	RefusedStepUpBrowserOnly          Refusal = "step_up_browser_only"
	RefusedStepUpNeeded               Refusal = "step_up_needed"
	RefusedStepUpPassword             Refusal = "step_up_password"
	RefusedTokenExpired               Refusal = "token_expired"
	RefusedTokenMissing               Refusal = "token_missing"
	RefusedTokenName                  Refusal = "token_name"
	RefusedTokenNameTaken             Refusal = "token_name_taken"
	RefusedTokenNotHere               Refusal = "token_not_here"
	RefusedTokenReadOnly              Refusal = "token_read_only"
	RefusedTokenRefused               Refusal = "token_refused"
	RefusedTokenScope                 Refusal = "token_scope"
	RefusedTokensFull                 Refusal = "tokens_full"
	RefusedTooManyRequests            Refusal = "too_many_requests"
	RefusedUpdateFilesUnreadable      Refusal = "update_files_unreadable"
	RefusedUpdateInstalling           Refusal = "update_installing"
	RefusedUpdateRequestKept          Refusal = "update_request_kept"
	RefusedUpdateSettingsRefused      Refusal = "update_settings_refused"
	RefusedUpdateWaiting              Refusal = "update_waiting"
	RefusedUpdateWaitsForRuns         Refusal = "update_waits_for_runs"
	RefusedUpdaterFailed              Refusal = "updater_failed"
	RefusedUpdaterMissing             Refusal = "updater_missing"
	RefusedUpdaterOff                 Refusal = "updater_off"
	RefusedUpdatesOff                 Refusal = "updates_off"
)

//go:embed locales/*/refusals.json
var refusalTexts embed.FS

// Text is the refusal in English, with values in it.
func (r Refusal) Text(values map[string]any) (Text, error) {
	texts, err := readTexts[Refusal, Text](refusalTexts, "refusals", language.AmericanEnglish)
	if err != nil {
		return Text{}, err
	}
	text, ok := texts[r]
	if !ok {
		return Text{}, &noTextError{code: string(r), in: language.AmericanEnglish}
	}
	return Text{
		Message: fill(text.Message, values, language.AmericanEnglish),
		Hint:    fill(text.Hint, values, language.AmericanEnglish),
	}, nil
}
