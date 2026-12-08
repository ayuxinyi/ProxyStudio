#import <Foundation/Foundation.h>
#import <Security/Authorization.h>
#import <SystemConfiguration/SystemConfiguration.h>
#include <stdlib.h>
#include <string.h>

// Foundation containers stand in for opaque SC handles. Owners remain alive for
// the entire case, so balancing borrowed/Create/Copy references is deterministic.
static id handles[6]; // prefs, location, services, selected, protocol, other
static unsigned live[6], issued, released;
static NSMutableDictionary *values;
static NSMutableArray *events, *visited;
static int mode;
static BOOL active, authorized, locked;
static AuthorizationRef authorization;

static void require(BOOL condition) { if (!condition) abort(); }
static void event(NSString *name) { require(active); [events addObject:name]; }
static NSDictionary *get(NSString *key) {
    id value = values[key];
    return value == [NSNull null] ? nil : value;
}
static void put(NSString *key, NSDictionary *value) { values[key] = value ?: (id)[NSNull null]; }
static void require_prefs(SCPreferencesRef prefs) {
    require(active && authorized && prefs == (SCPreferencesRef)handles[0] && live[0] == 1);
}
static void require_protocol(SCNetworkProtocolRef protocol) {
    require(locked && protocol == (SCNetworkProtocolRef)handles[4] && live[4] == 1);
}
CFTypeRef ps_tx_retain(CFTypeRef object) {
    for (int i = 0; i < 6; i++) {
        if (object == (CFTypeRef)handles[i]) {
            require(active);
            live[i]++; issued++;
            return CFRetain(object);
        }
    }
    abort();
}
void ps_tx_release(CFTypeRef object) {
    for (int i = 0; i < 6; i++) {
        if (object == (CFTypeRef)handles[i]) {
            require(active && live[i] > 0);
            // Releasing a live session lock would hide a missing unlock.
            require(i != 0 || !locked);
            live[i]--; released++;
            CFRelease(object);
            return;
        }
    }
    abort();
}
static NSDictionary *snapshot(NSDictionary *dictionary) {
    if (dictionary == nil) return @{ @"exists": @NO, @"encoded": @"" };
    NSData *data = [NSPropertyListSerialization dataWithPropertyList:dictionary
        format:NSPropertyListBinaryFormat_v1_0 options:0 error:NULL];
    require(data != nil);
    return @{ @"exists": @YES, @"encoded": [data base64EncodedStringWithOptions:0] };
}
static char *json(id object) {
    NSData *data = [NSJSONSerialization dataWithJSONObject:object options:0 error:NULL];
    require(data != nil);
    NSString *text = [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
    char *result = strdup([text UTF8String]);
    require(result != NULL);
    return result;
}

char *ps_transaction_begin(int selected, char **error) {
    @autoreleasepool {
        require(!active && selected >= 0 && selected < 20 && error != NULL && *error == NULL);
        active = YES; mode = selected; authorized = locked = NO;
        issued = released = 0;
        memset(live, 0, sizeof(live));
        values = [[NSMutableDictionary alloc] init];
        events = [[NSMutableArray alloc] init];
        visited = [[NSMutableArray alloc] init];
        NSDictionary *original = @{@"HTTPEnable": @0, @"ExceptionsList": @[@"*.invalid"],
            @"Unrelated": @{@"bytes": [NSData dataWithBytes:"\x01\x02\x03" length:3],
                @"stamp": [NSDate dateWithTimeIntervalSince1970:123456789], @"flag": @YES}};
        NSMutableDictionary *target = [[original mutableCopy] autorelease];
        target[@"HTTPEnable"] = @1;
        target[@"HTTPProxy"] = @"127.0.0.1";
        target[@"HTTPPort"] = @7890;
        NSDictionary *current = original;
        if (mode == 9 || mode == 18) {
            NSMutableDictionary *changed = [[original mutableCopy] autorelease];
            if (mode == 9) changed[@"HTTPEnable"] = @1;
            else changed[@"Unrelated"] = @{@"bytes": [NSData dataWithBytes:"\x04" length:1]};
            current = changed;
        } else if (mode == 14) {
            original = current = nil;
        } else if (mode == 15) {
            // Independent, semantically equal containers with native opaque types.
            NSData *xml = [NSPropertyListSerialization dataWithPropertyList:original
                format:NSPropertyListXMLFormat_v1_0 options:0 error:NULL];
            current = [NSPropertyListSerialization propertyListWithData:xml
                options:NSPropertyListImmutable format:NULL error:NULL];
            require(current != original && [current isEqualToDictionary:original]);
        } else if (mode == 16) {
            original = nil; current = @{};
        } else if (mode == 17) {
            original = @{}; current = nil;
        }
        put(@"before", original);
        put(@"target", mode == 13 ? nil : target);
        put(@"current", current);
        put(@"staged", current);
        put(@"persisted", current);
        put(@"runtime", current);
        put(@"otherBefore", @{@"HTTPEnable": @1, @"HTTPProxy": @"untouched.invalid"});
        put(@"otherAfter", get(@"otherBefore"));
        handles[0] = [[NSDictionary alloc] initWithObjectsAndKeys:@"prefs", @"handle", nil];
        handles[1] = [[NSDictionary alloc] initWithObjectsAndKeys:@"location", @"handle", nil];
        handles[3] = [[NSDictionary alloc] initWithObjectsAndKeys:
            mode == 6 ? @"synthetic-recreated-id" : @"synthetic-selected-id", @"id",
            mode == 19 ? @"Renamed synthetic service" : @"Synthetic service", @"name", nil];
        handles[4] = [[NSDictionary alloc] initWithObjectsAndKeys:@"protocol", @"handle", nil];
        handles[5] = [[NSDictionary alloc] initWithObjectsAndKeys:@"synthetic-other-id", @"id",
            @"Other synthetic service", @"name", nil];
        NSArray *services = mode == 5 ? @[handles[5]] : mode == 19 ? @[handles[5], handles[3]] : @[handles[3], handles[5]];
        handles[2] = [services retain];
        return json(@{@"before": snapshot(original), @"target": snapshot(get(@"target"))});
    }
}

char *ps_transaction_report(char **error) {
    @autoreleasepool {
        require(active && error != NULL && *error == NULL);
        unsigned outstanding = 0;
        for (int i = 0; i < 6; i++) outstanding += live[i];
        NSMutableDictionary *report = [NSMutableDictionary dictionaryWithDictionary:@{
            @"events": events, @"visitedIDs": visited, @"referencesIssued": @(issued),
            @"referencesReleased": @(released), @"outstandingReferences": @(outstanding),
            @"authorizationLive": authorization != NULL ? @YES : @NO, @"lockLive": @(locked)}];
        for (NSString *key in @[@"before", @"target", @"current", @"staged", @"persisted", @"runtime", @"otherBefore", @"otherAfter"])
            report[key] = snapshot(get(key));
        char *result = json(report);
        // No checker reset can mask a leak from the production bridge.
        require(outstanding == 0 && authorization == NULL && !locked);
        for (int i = 0; i < 6; i++) { [handles[i] release]; handles[i] = nil; }
        [values release]; [events release]; [visited release];
        values = nil; events = visited = nil; active = authorized = NO;
        return result;
    }
}

OSStatus ps_tx_create(const AuthorizationRights *rights, const AuthorizationEnvironment *environment,
                     AuthorizationFlags flags, AuthorizationRef *result) {
    event(@"create-authorization");
    require(rights == NULL && environment == kAuthorizationEmptyEnvironment && flags == 0 &&
            result != NULL && authorization == NULL && [events count] == 1);
    authorization = (AuthorizationRef)&authorization;
    *result = authorization;
    return errAuthorizationSuccess;
}
OSStatus ps_tx_rights(AuthorizationRef auth, const AuthorizationRights *rights,
                     const AuthorizationEnvironment *environment, AuthorizationFlags flags,
                     AuthorizationRights **result) {
    event(@"authorize");
    require(auth == authorization && auth != NULL && !authorized && rights != NULL &&
        rights->count == 1 && rights->items != NULL && rights->items[0].name != NULL &&
        strcmp(rights->items[0].name, "system.preferences.network") == 0 &&
        rights->items[0].valueLength == 0 && rights->items[0].value == NULL &&
        rights->items[0].flags == 0 && environment == kAuthorizationEmptyEnvironment &&
        flags == (kAuthorizationFlagInteractionAllowed | kAuthorizationFlagExtendRights) && result == NULL);
    authorized = YES;
    return errAuthorizationSuccess;
}
OSStatus ps_tx_free(AuthorizationRef auth, AuthorizationFlags flags) {
    event(@"free-authorization");
    require(auth == authorization && auth != NULL && flags == 0 && !locked);
    for (int i = 0; i < 6; i++) require(live[i] == 0);
    authorization = NULL; authorized = NO;
    return errAuthorizationSuccess;
}
SCPreferencesRef ps_tx_authorized_preferences(CFAllocatorRef allocator, CFStringRef name,
                                              CFStringRef prefs_id, AuthorizationRef auth) {
    event(@"open-preferences");
    require(authorized && auth == authorization && allocator == NULL && prefs_id == NULL &&
            name != NULL && CFEqual(name, CFSTR("ProxyStudio")));
    return mode == 1 ? NULL : (SCPreferencesRef)ps_tx_retain((CFTypeRef)handles[0]);
}
Boolean ps_tx_lock(SCPreferencesRef prefs, Boolean wait) {
    event(@"lock"); require_prefs(prefs); require(!locked && !wait);
    locked = mode != 2;
    return locked;
}
Boolean ps_tx_unlock(SCPreferencesRef prefs) {
    event(@"unlock"); require_prefs(prefs); require(locked);
    locked = NO;
    return TRUE;
}
SCNetworkSetRef ps_tx_location(SCPreferencesRef prefs) {
    event(@"current-location"); require_prefs(prefs); require(locked);
    return mode == 3 ? NULL : (SCNetworkSetRef)ps_tx_retain((CFTypeRef)handles[1]);
}
CFArrayRef ps_tx_services(SCNetworkSetRef set) {
    event(@"services"); require(locked && set == (SCNetworkSetRef)handles[1] && live[1] == 1);
    return mode == 4 ? NULL : (CFArrayRef)ps_tx_retain((CFTypeRef)handles[2]);
}
CFStringRef ps_tx_service_id(SCNetworkServiceRef service) {
    event(@"service-id");
    require(locked && live[2] == 1 && (service == (SCNetworkServiceRef)handles[3] || service == (SCNetworkServiceRef)handles[5]));
    NSString *identifier = ((NSDictionary *)service)[@"id"];
    [visited addObject:identifier];
    return (CFStringRef)identifier;
}
SCNetworkProtocolRef ps_tx_protocol(SCNetworkServiceRef service, CFStringRef type) {
    event(@"protocol");
    require(locked && service == (SCNetworkServiceRef)handles[3] && live[3] == 1 &&
            CFEqual(((NSDictionary *)service)[@"id"], CFSTR("synthetic-selected-id")) &&
            CFEqual(type, kSCNetworkProtocolTypeProxies));
    return mode == 7 ? NULL : (SCNetworkProtocolRef)ps_tx_retain((CFTypeRef)handles[4]);
}
Boolean ps_tx_enabled(SCNetworkProtocolRef protocol) {
    event(@"protocol-enabled"); require_protocol(protocol);
    return mode != 8;
}
CFDictionaryRef ps_tx_configuration(SCNetworkProtocolRef protocol) {
    event(@"read-current"); require_protocol(protocol);
    return (CFDictionaryRef)get(@"current");
}
Boolean ps_tx_stage(SCNetworkProtocolRef protocol, CFDictionaryRef dictionary) {
    event(@"stage"); require_protocol(protocol);
    NSDictionary *target = get(@"target");
    require((dictionary == NULL && target == nil) ||
        (dictionary != NULL && [(NSDictionary *)dictionary isEqualToDictionary:target]));
    if (mode == 10) return FALSE;
    put(@"staged", (NSDictionary *)dictionary);
    return TRUE;
}
Boolean ps_tx_commit(SCPreferencesRef prefs) {
    event(@"commit"); require_prefs(prefs); require(locked);
    if (mode == 11) return FALSE;
    put(@"persisted", get(@"staged"));
    return TRUE;
}
Boolean ps_tx_apply(SCPreferencesRef prefs) {
    event(@"apply"); require_prefs(prefs); require(locked);
    if (mode == 12) return FALSE;
    put(@"runtime", get(@"persisted"));
    return TRUE;
}
int ps_tx_error(void) { require(active); return 9001; }
const char *ps_tx_error_string(int code) { require(code == 9001); return "injected transaction failure"; }

// These production read-only entrypoints must never be reached by this writer.
SCPreferencesRef ps_tx_preferences(CFAllocatorRef a, CFStringRef b, CFStringRef c) { (void)a; (void)b; (void)c; abort(); }
CFArrayRef ps_tx_order(SCNetworkSetRef set) { (void)set; abort(); }
CFStringRef ps_tx_service_name(SCNetworkServiceRef service) { (void)service; abort(); }
Boolean ps_tx_service_enabled(SCNetworkServiceRef service) { (void)service; abort(); }
