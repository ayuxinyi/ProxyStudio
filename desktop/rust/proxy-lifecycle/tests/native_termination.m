#import <AppKit/AppKit.h>
#import <assert.h>
#import <objc/runtime.h>

int ps_route_application_termination(void (*request)(void));
static unsigned Requests = 0;
static void RequestExit(void) { Requests++; }

@interface ExistingPolicy : NSObject <NSApplicationDelegate>
@end
@implementation ExistingPolicy
- (NSApplicationTerminateReply)applicationShouldTerminate:(NSApplication *)sender {
    return NSTerminateNow;
}
@end

@interface InheritedPolicy : ExistingPolicy
@end
@implementation InheritedPolicy
@end

@interface OtherDelegate : NSObject <NSApplicationDelegate>
- (NSString *)sentinel;
@end
@implementation OtherDelegate
- (NSString *)sentinel { return @"delegate-preserved"; }
@end

int main(void) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        assert(ps_route_application_termination(NULL) == 0);
        NSApp.delegate = nil;
        assert(ps_route_application_termination(RequestExit) == 0);
        ExistingPolicy *existing = [ExistingPolicy new];
        NSApp.delegate = existing;
        assert(ps_route_application_termination(RequestExit) == 0);
        assert([existing applicationShouldTerminate:NSApp] == NSTerminateNow);
        InheritedPolicy *inherited = [InheritedPolicy new];
        NSApp.delegate = inherited;
        assert(ps_route_application_termination(RequestExit) == 0);
        assert([inherited applicationShouldTerminate:NSApp] == NSTerminateNow);

        OtherDelegate *delegate = [OtherDelegate new];
        NSApp.delegate = delegate;
        assert(ps_route_application_termination(RequestExit) == 1);
        assert(NSApp.delegate == delegate);
        assert([[delegate sentinel] isEqualToString:@"delegate-preserved"]);
        assert([NSApp.delegate applicationShouldTerminate:NSApp] == NSTerminateCancel);
        assert(Requests == 1);
        assert([NSApp.delegate applicationShouldTerminate:NSApp] == NSTerminateCancel);
        assert(Requests == 2);
        assert(ps_route_application_termination(RequestExit) == 1);
        assert([NSApp.delegate applicationShouldTerminate:NSApp] == NSTerminateCancel);
        assert(Requests == 3);
        puts("native termination: existing/inherited policy preserved; typed Cancel and callback routing passed");
        NSApp.delegate = nil;
    }
    return 0;
}
