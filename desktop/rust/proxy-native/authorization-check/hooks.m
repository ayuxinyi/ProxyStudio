#import <Security/Authorization.h>
#import <SystemConfiguration/SystemConfiguration.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

// Matches the repr(C) Rust report. A separate process runs the cases serially.
typedef struct {
    uint32_t creates, requests, frees, preferences, violations;
    uint32_t create_flags, request_flags, query_flags, free_flags;
    int32_t create_status, request_status;
} CheckReport;

static CheckReport report;
static int mode;
static AuthorizationRef issued;

static int uses_security(void) {
#ifdef PS_CHECK_INTERACTIVE
    return mode == 5 || mode == 6;
#else
    return mode == 5;
#endif
}

void ps_check_begin(int selected) {
    int maximum = 5;
#ifdef PS_CHECK_INTERACTIVE
    maximum = 6;
#endif
    if (selected < 0 || selected > maximum || issued != NULL) abort();
    memset(&report, 0, sizeof(report));
    report.create_status = report.request_status = INT32_MIN;
    mode = selected;
}

CheckReport ps_check_report(void) { return report; }

OSStatus ps_check_create(const AuthorizationRights *rights,
                        const AuthorizationEnvironment *environment,
                        AuthorizationFlags flags, AuthorizationRef *authorization) {
    report.creates++;
    report.create_flags = flags;
    if (rights != NULL || environment != kAuthorizationEmptyEnvironment ||
        flags != kAuthorizationFlagDefaults || authorization == NULL || issued != NULL) {
        report.violations++;
        return errAuthorizationInternal;
    }
    *authorization = NULL;
    if (mode == 0) {
        report.create_status = errAuthorizationDenied;
    } else if (uses_security()) {
        report.create_status = AuthorizationCreate(rights, environment, flags, authorization);
        issued = *authorization;
    } else {
        // Never pass this sentinel to Security; only the injected cases use it.
        issued = (AuthorizationRef)&report;
        *authorization = issued;
        report.create_status = errAuthorizationSuccess;
    }
    return report.create_status;
}

OSStatus ps_check_rights(AuthorizationRef authorization, const AuthorizationRights *rights,
                        const AuthorizationEnvironment *environment, AuthorizationFlags flags,
                        AuthorizationRights **authorized_rights) {
    report.requests++;
    report.request_flags = flags;
    if (authorization == NULL || authorization != issued || rights == NULL ||
        rights->count != 1 || rights->items == NULL || rights->items[0].name == NULL ||
        strcmp(rights->items[0].name, "system.preferences.network") != 0 ||
        rights->items[0].valueLength != 0 || rights->items[0].value != NULL ||
        rights->items[0].flags != 0 || environment != kAuthorizationEmptyEnvironment ||
        flags != (kAuthorizationFlagInteractionAllowed | kAuthorizationFlagExtendRights) ||
        authorized_rights != NULL) {
        report.violations++;
        return errAuthorizationInternal;
    }
    switch (mode) {
        case 1: report.request_status = errAuthorizationCanceled; break;
        case 2: report.request_status = errAuthorizationDenied; break;
        case 3: report.request_status = errAuthorizationInteractionNotAllowed; break;
        case 4: report.request_status = errAuthorizationSuccess; break;
        case 5:
            // Query only rights already associated with the fresh AuthorizationRef.
            // This deliberately does NOT run production's extend/interaction flow,
            // acquire new rights, or clear any shared authorization credentials.
            report.query_flags = kAuthorizationFlagDefaults;
            report.request_status = AuthorizationCopyRights(authorization, rights, environment,
                                                            report.query_flags, NULL);
            break;
#ifdef PS_CHECK_INTERACTIVE
        case 6:
            // Explicit opt-in binary only: forward the exact production flags.
            // Preferences creation below remains unconditionally fenced.
            report.query_flags = flags;
            report.request_status = AuthorizationCopyRights(authorization, rights, environment, flags, NULL);
            break;
#endif
        default: abort();
    }
    return report.request_status;
}

OSStatus ps_check_free(AuthorizationRef authorization, AuthorizationFlags flags) {
    report.frees++;
    report.free_flags = flags;
    if (authorization == NULL || authorization != issued || flags != kAuthorizationFlagDefaults) {
        report.violations++;
        return errAuthorizationInternal;
    }
    OSStatus status = uses_security() ? AuthorizationFree(authorization, flags) : errAuthorizationSuccess;
    issued = NULL;
    if (status != errAuthorizationSuccess) report.violations++;
    return status;
}

SCPreferencesRef ps_check_preferences(CFAllocatorRef allocator, CFStringRef name, CFStringRef prefs_id) {
    (void)allocator; (void)name; (void)prefs_id;
    report.violations++;
    return NULL;
}

SCPreferencesRef ps_check_authorized_preferences(CFAllocatorRef allocator, CFStringRef name,
                                                CFStringRef prefs_id, AuthorizationRef authorization) {
    (void)allocator; (void)name; (void)prefs_id;
    report.preferences++;
    if (authorization == NULL || authorization != issued || report.request_status != errAuthorizationSuccess)
        report.violations++;
    // Even unexpected authorization success cannot open a preferences session.
    return NULL;
}

// A regression past the session fence terminates the check before any OS call.
Boolean ps_check_lock(SCPreferencesRef prefs, Boolean wait) { (void)prefs; (void)wait; abort(); }
Boolean ps_check_unlock(SCPreferencesRef prefs) { (void)prefs; abort(); }
Boolean ps_check_set(SCNetworkProtocolRef protocol, CFDictionaryRef value) { (void)protocol; (void)value; abort(); }
Boolean ps_check_commit(SCPreferencesRef prefs) { (void)prefs; abort(); }
Boolean ps_check_apply(SCPreferencesRef prefs) { (void)prefs; abort(); }
