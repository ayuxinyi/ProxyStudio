#import <AppKit/AppKit.h>
#import <objc/runtime.h>

static void (*PSRequestExit)(void) = NULL;

@interface PSNativeTermination : NSObject
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender;
@end

@implementation PSNativeTermination
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    // Cancel AppKit's direct termination even when idle. Tauri's queued exit
    // performs the existing atomic policy check and normal runtime cleanup.
    if (PSRequestExit != NULL) PSRequestExit();
    return NSTerminateCancel;
}
@end

int ps_route_application_termination(void (*request)(void)) {
    if (![NSThread isMainThread] || NSApp == nil || request == NULL) return 0;
    id delegate = NSApp.delegate;
    if (delegate == nil) return 0;

    SEL selector = @selector(applicationShouldTerminate:);
    Class delegateClass = object_getClass(delegate);
    Method route = class_getInstanceMethod([PSNativeTermination class], selector);
    Method existing = class_getInstanceMethod(delegateClass, selector);
    // Never overwrite a future runtime or another plugin's termination policy.
    if (existing != NULL && method_getImplementation(existing) != method_getImplementation(route)) return 0;
    if (existing == NULL && !class_addMethod(delegateClass, selector,
            method_getImplementation(route), method_getTypeEncoding(route))) return 0;

    PSRequestExit = request;
    // AppKit caches optional delegate methods. Refresh those flags while
    // retaining the same Tao delegate and all of its other implementations.
    NSApp.delegate = nil;
    NSApp.delegate = delegate;
    return 1;
}
