import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:kiit_api_client/kiit_api_client.dart';
import 'package:kiit_contracts/kiit_contracts.dart';
import 'package:kiitpulse/app/app.dart';
import 'package:kiitpulse/core/native/proximity_guard.dart';
import 'package:kiitpulse/core/providers.dart';
import 'package:kiitpulse/features/radar/presentation/radar_providers.dart';
import 'package:kiitpulse/features/voice_room/presentation/voice_providers.dart';

/// The voice gate, from the student's side: when the deployment says voice
/// is off, the room says so plainly and offers no join button to tap.
Future<void> settle(WidgetTester tester, [int ms = 700]) async {
  await tester.pump();
  await tester.pump(Duration(milliseconds: ms));
  await tester.pump(Duration(milliseconds: ms));
}

void main() {
  test('server config defaults to voice off', () {
    expect(ServerConfig.off.voiceEnabled, isFalse);
    expect(ServerConfig.fromJson(const {}).voiceEnabled, isFalse);
    expect(
      ServerConfig.fromJson(const {'voice_enabled': true}).voiceEnabled,
      isTrue,
    );
    expect(
      ServerConfig.fromJson(const {'voice_enabled': false}).voiceEnabled,
      isFalse,
    );
  });

  test('config provider resolves a gated-off deployment as off', () async {
    final gateway = DemoGateway(voiceEnabled: false);
    addTearDown(gateway.dispose);
    final container = ProviderContainer(
      overrides: [pulseGatewayProvider.overrideWithValue(gateway)],
    );
    addTearDown(container.dispose);
    final config = await container.read(serverConfigProvider.future);
    expect(config.voiceEnabled, isFalse);
  });

  testWidgets('topic room is honest when voice is gated off', (tester) async {
    final gateway = DemoGateway(
      pace: const Duration(milliseconds: 50),
      voiceEnabled: false,
    );
    addTearDown(gateway.dispose);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [
          pulseGatewayProvider.overrideWithValue(gateway),
          proximityProvider.overrideWith((ref) async {
            return ProximityResult(
              zone: CampusZone.campus15,
              status: LocationSecurityLevel.verified,
              latitude: ProximityGuard.devFallbackLat,
              longitude: ProximityGuard.devFallbackLng,
              accuracyMetres: 12,
            );
          }),
        ],
        child: const KIITPulseApp(),
      ),
    );
    await settle(tester);

    await tester.enterText(find.byType(TextField), '241551058@kiit.ac.in');
    await tester.tap(find.byType(Checkbox));
    await tester.pump();
    await tester.tap(find.text('Email me a code'));
    await settle(tester);
    await tester.enterText(find.byType(TextField), '000000');
    await tester.tap(find.text('Enter the campus radar'));
    await settle(tester);

    await tester.tap(find.textContaining('#Campus15-DSA-Viva'));
    await settle(tester);

    expect(
      find.text('Voice stages are off on this deployment'),
      findsOneWidget,
    );
    expect(find.text('Join to listen'), findsNothing);
    expect(find.text('LIVE STAGE'), findsNothing);

    // Unmount and dispose explicitly: addTearDown runs after the
    // pending-timer invariant check on some Flutter versions, and the
    // demo gateway's clock/chatter timers would still be live.
    await tester.pumpWidget(const SizedBox());
    await tester.pump();
    gateway.dispose();
  });
}
