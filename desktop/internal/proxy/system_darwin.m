#import <Foundation/Foundation.h>
#import <Security/Authorization.h>
#import <SystemConfiguration/SystemConfiguration.h>
#include "system_darwin.h"

static void ps_error(char **error, NSString *message) {
    if (error != NULL && *error == NULL) {
        *error = strdup([message UTF8String]);
    }
}

static void ps_sc_error(char **error, NSString *phase) {
    ps_error(error, [NSString stringWithFormat:@"%@（%s）", phase, SCErrorString(SCError())]);
}

static char *ps_json(id object, char **error) {
    NSData *data = [NSJSONSerialization dataWithJSONObject:object options:0 error:NULL];
    if (data == nil) {
        ps_error(error, @"无法序列化系统配置结果");
        return NULL;
    }
    NSString *json = [[[NSString alloc] initWithData:data encoding:NSUTF8StringEncoding] autorelease];
    return strdup([json UTF8String]);
}

static NSDictionary *ps_dictionary(const char *value, int exists, char **error) {
    if (!exists) {
        return nil;
    }
    NSString *base64 = [NSString stringWithUTF8String:value];
    NSData *data = [[[NSData alloc] initWithBase64EncodedString:base64 options:0] autorelease];
    if (data == nil || [data length] == 0) {
        ps_error(error, @"系统代理配置编码无效");
        return nil;
    }
    id object = [NSPropertyListSerialization propertyListWithData:data
                                                        options:NSPropertyListImmutable
                                                         format:NULL error:NULL];
    if (![object isKindOfClass:[NSDictionary class]]) {
        ps_error(error, @"系统代理配置必须是属性列表字典");
        return nil;
    }
    return object;
}

static char *ps_value(NSDictionary *dictionary, char **error) {
    if (dictionary == nil) {
        return ps_json(@{@"exists": @NO, @"items": [NSNull null]}, error);
    }
    NSData *data = [NSPropertyListSerialization dataWithPropertyList:dictionary
                                                            format:NSPropertyListBinaryFormat_v1_0
                                                           options:0 error:NULL];
    if (data == nil) {
        ps_error(error, @"无法备份完整的系统代理属性列表，未修改配置");
        return NULL;
    }
    return ps_json(@{@"exists": @YES, @"items": @[[data base64EncodedStringWithOptions:0]], @"kind": @"plist"}, error);
}

// Restrict targets to the current network location. The display name can change;
// callers always address a service by its stable SystemConfiguration ID.
static SCNetworkServiceRef ps_copy_service(SCPreferencesRef prefs, NSString *serviceID, char **error) {
    SCNetworkSetRef set = SCNetworkSetCopyCurrent(prefs);
    if (set == NULL) {
        ps_sc_error(error, @"无法读取当前网络位置");
        return NULL;
    }
    CFArrayRef services = SCNetworkSetCopyServices(set);
    CFRelease(set);
    if (services == NULL) {
        ps_sc_error(error, @"无法读取当前网络服务");
        return NULL;
    }
    SCNetworkServiceRef selected = NULL;
    for (CFIndex i = 0; i < CFArrayGetCount(services); i++) {
        SCNetworkServiceRef service = (SCNetworkServiceRef)CFArrayGetValueAtIndex(services, i);
        CFStringRef identifier = SCNetworkServiceGetServiceID(service);
        if (identifier != NULL && [(NSString *)identifier isEqualToString:serviceID]) {
            selected = (SCNetworkServiceRef)CFRetain(service);
            break;
        }
    }
    CFRelease(services);
    if (selected == NULL) {
        ps_error(error, @"网络服务已移除或不属于当前网络位置，请重新选择服务");
    }
    return selected;
}

static SCNetworkProtocolRef ps_copy_proxies(SCPreferencesRef prefs, NSString *serviceID, char **error) {
    SCNetworkServiceRef service = ps_copy_service(prefs, serviceID, error);
    if (service == NULL) {
        return NULL;
    }
    SCNetworkProtocolRef protocol = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies);
    CFRelease(service);
    if (protocol == NULL) {
        ps_error(error, @"此网络服务没有可管理的代理协议，请在系统设置中检查该服务");
        return NULL;
    }
    if (!SCNetworkProtocolGetEnabled(protocol)) {
        CFRelease(protocol);
        ps_error(error, @"此网络服务的代理协议已停用，请在系统设置中检查该服务");
        return NULL;
    }
    return protocol;
}

char *ps_system_services(char **error) {
    @autoreleasepool {
        SCPreferencesRef prefs = SCPreferencesCreate(NULL, CFSTR("ProxyStudio read"), NULL);
        if (prefs == NULL) {
            ps_sc_error(error, @"无法读取网络偏好设置");
            return NULL;
        }
        SCNetworkSetRef set = SCNetworkSetCopyCurrent(prefs);
        if (set == NULL) {
            CFRelease(prefs);
            ps_sc_error(error, @"无法读取当前网络位置");
            return NULL;
        }
        CFArrayRef services = SCNetworkSetCopyServices(set);
        CFArrayRef orderRef = SCNetworkSetGetServiceOrder(set);
        NSArray *order = orderRef == NULL ? @[] : (NSArray *)orderRef;
        NSMutableArray *result = [NSMutableArray array];
        if (services != NULL) {
            for (CFIndex i = 0; i < CFArrayGetCount(services); i++) {
                SCNetworkServiceRef service = (SCNetworkServiceRef)CFArrayGetValueAtIndex(services, i);
                CFStringRef identifier = SCNetworkServiceGetServiceID(service);
                CFStringRef name = SCNetworkServiceGetName(service);
                if (identifier == NULL) {
                    continue;
                }
                [result addObject:@{@"id": (NSString *)identifier,
                                    @"name": name == NULL ? (NSString *)identifier : (NSString *)name,
                                    @"enabled": SCNetworkServiceGetEnabled(service) ? @YES : @NO}];
            }
            CFRelease(services);
        } else {
            ps_sc_error(error, @"无法读取网络服务列表");
        }
        [result sortUsingComparator:^NSComparisonResult(NSDictionary *left, NSDictionary *right) {
            NSUInteger first = [order indexOfObject:left[@"id"]];
            NSUInteger second = [order indexOfObject:right[@"id"]];
            if (first != second) {
                return first < second ? NSOrderedAscending : NSOrderedDescending;
            }
            return [left[@"name"] localizedStandardCompare:right[@"name"]];
        }];
        char *json = *error == NULL ? ps_json(result, error) : NULL;
        CFRelease(set);
        CFRelease(prefs);
        return json;
    }
}

char *ps_system_read(const char *service_id, char **error) {
    @autoreleasepool {
        SCPreferencesRef prefs = SCPreferencesCreate(NULL, CFSTR("ProxyStudio read"), NULL);
        if (prefs == NULL) {
            ps_sc_error(error, @"无法读取网络偏好设置");
            return NULL;
        }
        SCNetworkProtocolRef protocol = ps_copy_proxies(prefs, [NSString stringWithUTF8String:service_id], error);
        char *result = NULL;
        if (protocol != NULL) {
            result = ps_value((NSDictionary *)SCNetworkProtocolGetConfiguration(protocol), error);
            CFRelease(protocol);
        }
        CFRelease(prefs);
        return result;
    }
}

static BOOL ps_auth_configured(NSDictionary *dictionary) {
    for (id key in dictionary) {
        if (![key isKindOfClass:[NSString class]]) {
            return YES;
        }
        NSString *name = [(NSString *)key lowercaseString];
        BOOL relevant = [name hasPrefix:@"http"] || [name hasPrefix:@"socks"];
        BOOL secret = [name containsString:@"user"] || [name containsString:@"password"] || [name containsString:@"auth"];
        if (!relevant || !secret) {
            continue;
        }
        id value = dictionary[key];
        if ([value isKindOfClass:[NSString class]] && [(NSString *)value length] == 0) {
            continue;
        }
        if ([value isKindOfClass:[NSNumber class]] && ![(NSNumber *)value boolValue]) {
            continue;
        }
        return YES;
    }
    return NO;
}

char *ps_system_prepare(const char *value, int exists, int enabled,
                        const char *http_host, int http_port,
                        const char *socks_host, int socks_port, char **error) {
    @autoreleasepool {
        NSDictionary *original = ps_dictionary(value, exists, error);
        if (*error != NULL) {
            return NULL;
        }
        if (enabled && ps_auth_configured(original)) {
            ps_error(error, @"此服务已配置代理认证。为保留原凭据，首版不改写此服务；请使用其他服务或在系统设置中处理");
            return NULL;
        }
        NSMutableDictionary *next = original == nil ? [NSMutableDictionary dictionary] : [[original mutableCopy] autorelease];
        next[@"HTTPEnable"] = @(enabled != 0);
        next[@"HTTPSEnable"] = @(enabled != 0);
        next[@"SOCKSEnable"] = @(enabled != 0 && socks_port != 0);
        if (enabled) {
            NSString *host = [NSString stringWithUTF8String:http_host];
            next[@"HTTPProxy"] = host;
            next[@"HTTPPort"] = @(http_port);
            next[@"HTTPSProxy"] = host;
            next[@"HTTPSPort"] = @(http_port);
            if (socks_port != 0) {
                next[@"SOCKSProxy"] = [NSString stringWithUTF8String:socks_host];
                next[@"SOCKSPort"] = @(socks_port);
            }
            // Pausing automatic proxies is explicit; their definitions survive
            // in this dictionary and in the preceding complete backup.
            next[@"ProxyAutoConfigEnable"] = @0;
            next[@"ProxyAutoDiscoveryEnable"] = @0;
        }
        return ps_value(next, error);
    }
}

static BOOL ps_flag(NSDictionary *dictionary, NSString *key) {
    id value = dictionary[key];
    return [value isKindOfClass:[NSNumber class]] && [(NSNumber *)value boolValue];
}

char *ps_system_status(const char *value, int exists, char **error) {
    @autoreleasepool {
        NSDictionary *dictionary = ps_dictionary(value, exists, error);
        if (*error != NULL) {
            return NULL;
        }
        NSMutableArray *manual = [NSMutableArray array];
        if (ps_flag(dictionary, @"HTTPEnable")) [manual addObject:@"HTTP"];
        if (ps_flag(dictionary, @"HTTPSEnable")) [manual addObject:@"HTTPS"];
        if (ps_flag(dictionary, @"SOCKSEnable")) [manual addObject:@"SOCKS"];
        NSMutableArray *parts = [NSMutableArray array];
        [parts addObject:[manual count] == 0 ? @"手动代理已关闭" : [NSString stringWithFormat:@"手动代理：%@", [manual componentsJoinedByString:@" / "]]];
        if (ps_flag(dictionary, @"ProxyAutoConfigEnable")) [parts addObject:@"PAC 已启用"];
        if (ps_flag(dictionary, @"ProxyAutoDiscoveryEnable")) [parts addObject:@"自动发现已启用"];
        return ps_json(@{@"enabled": [manual count] > 0 ? @YES : @NO, @"summary": [parts componentsJoinedByString:@"；"]}, error);
    }
}

static BOOL ps_same_dictionary(NSDictionary *first, NSDictionary *second) {
    return first == second || (first != nil && second != nil && [first isEqualToDictionary:second]);
}

int ps_system_equal(const char *left, int left_exists, const char *right, int right_exists) {
    @autoreleasepool {
        char *error = NULL;
        NSDictionary *first = ps_dictionary(left, left_exists, &error);
        NSDictionary *second = ps_dictionary(right, right_exists, &error);
        BOOL equal = error == NULL && ps_same_dictionary(first, second);
        free(error);
        return equal;
    }
}

int ps_system_write(const char *service_id, const char *before, int before_exists,
                    const char *after, int after_exists, char **error) {
    @autoreleasepool {
        NSDictionary *original = ps_dictionary(before, before_exists, error);
        NSDictionary *next = ps_dictionary(after, after_exists, error);
        if (*error != NULL) {
            return 0;
        }
        // Authorization is requested by the OS. No credentials cross this bridge.
        AuthorizationRef authorization = NULL;
        OSStatus status = AuthorizationCreate(NULL, kAuthorizationEmptyEnvironment, kAuthorizationFlagDefaults, &authorization);
        if (status != errAuthorizationSuccess) {
            ps_error(error, @"无法创建系统网络配置授权，未提交更改");
            return 0;
        }
        AuthorizationItem item = {"system.preferences.network", 0, NULL, 0};
        AuthorizationRights rights = {1, &item};
        status = AuthorizationCopyRights(authorization, &rights, kAuthorizationEmptyEnvironment,
                                         kAuthorizationFlagInteractionAllowed | kAuthorizationFlagExtendRights,
                                         NULL);
        if (status != errAuthorizationSuccess) {
            AuthorizationFree(authorization, kAuthorizationFlagDefaults);
            ps_error(error, status == errAuthorizationCanceled ? @"已取消系统网络配置授权，未提交更改" : @"系统网络配置授权被拒绝，未提交更改");
            return 0;
        }
        // Create and read the preferences session only after authorization. A
        // native prompt can stay open while another process edits the settings.
        SCPreferencesRef prefs = SCPreferencesCreateWithAuthorization(NULL, CFSTR("ProxyStudio"), NULL, authorization);
        if (prefs == NULL) {
            ps_sc_error(error, @"无法打开已授权的网络偏好设置，未提交更改");
            AuthorizationFree(authorization, kAuthorizationFlagDefaults);
            return 0;
        }
        if (!SCPreferencesLock(prefs, FALSE)) {
            ps_sc_error(error, @"网络偏好设置正忙或无法锁定，未提交更改");
            CFRelease(prefs);
            AuthorizationFree(authorization, kAuthorizationFlagDefaults);
            return 0;
        }
        SCNetworkProtocolRef protocol = ps_copy_proxies(prefs, [NSString stringWithUTF8String:service_id], error);
        BOOL success = NO;
        if (protocol != NULL) {
            NSDictionary *current = (NSDictionary *)SCNetworkProtocolGetConfiguration(protocol);
            if (!ps_same_dictionary(original, current)) {
                ps_error(error, @"系统代理配置已被其他程序修改，已停止覆盖。请刷新后重试");
            } else if (!SCNetworkProtocolSetConfiguration(protocol, (CFDictionaryRef)next)) {
                ps_sc_error(error, @"无法设置系统代理配置，未提交更改");
            } else if (!SCPreferencesCommitChanges(prefs)) {
                ps_sc_error(error, @"系统代理配置提交失败，请刷新状态并检查备份");
            } else if (!SCPreferencesApplyChanges(prefs)) {
                ps_sc_error(error, @"配置已保存，但应用到运行系统失败，可能部分生效。请刷新状态或使用备份恢复");
            } else {
                success = YES;
            }
            CFRelease(protocol);
        }
        SCPreferencesUnlock(prefs);
        CFRelease(prefs);
        AuthorizationFree(authorization, kAuthorizationFlagDefaults);
        return success;
    }
}
