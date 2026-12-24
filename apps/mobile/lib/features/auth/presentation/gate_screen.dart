import 'package:flutter/material.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:kiit_ui/kiit_ui.dart';

import '../../../core/auth/auth_controller.dart';

/// The sign-in gate.
///
/// One field, one button, one constraint stated plainly. The domain rule is
/// shown before the user types, not as an error afterwards - an angry red
/// "only @kiit.ac.in" message after a failed attempt is a worse experience than
/// a hint that was visible from the start.
class GateScreen extends ConsumerStatefulWidget {
  const GateScreen({super.key});

  @override
  ConsumerState<GateScreen> createState() => _GateScreenState();
}

class _GateScreenState extends ConsumerState<GateScreen>
    with SingleTickerProviderStateMixin {
  final _controller = TextEditingController();
  final _codeController = TextEditingController();
  bool _agreedToRules = false;
  final _focus = FocusNode();
  late final AnimationController _intro = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 760),
  );

  @override
  void initState() {
    super.initState();
    _intro.forward();
  }

  @override
  void dispose() {
    _controller.dispose();
    _codeController.dispose();
    _focus.dispose();
    _intro.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    FocusScope.of(context).unfocus();
    final auth = ref.read(authControllerProvider);
    final notifier = ref.read(authControllerProvider.notifier);
    if (auth is AwaitingCode) {
      await notifier.verifyCode(_codeController.text);
    } else {
      await notifier.requestCode(_controller.text);
    }
  }

  @override
  Widget build(BuildContext context) {
    final auth = ref.watch(authControllerProvider);
    final busy = auth is SigningIn;
    final awaiting = auth is AwaitingCode ? auth : null;
    final error = auth is SignedOut
        ? auth.error
        : awaiting?.error;

    return Scaffold(
      body: SafeArea(
        child: Center(
          child: SingleChildScrollView(
            padding: const EdgeInsets.symmetric(horizontal: 26, vertical: 32),
            child: ConstrainedBox(
              constraints: const BoxConstraints(maxWidth: 420),
              child: AnimatedBuilder(
                animation: _intro,
                builder: (context, child) {
                  final t = Curves.easeOutCubic.transform(_intro.value);
                  return Opacity(
                    opacity: t,
                    child: Transform.translate(
                      offset: Offset(0, 18 * (1 - t)),
                      child: child,
                    ),
                  );
                },
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  mainAxisSize: MainAxisSize.min,
                  children: [
                    const _RadarMark(),
                    const SizedBox(height: 26),
                    Text(
                      'KIITPulse',
                      style: PulseType.display(34).copyWith(
                        color: PulsePalette.textPrimary,
                        letterSpacing: -1,
                      ),
                    ),
                    const SizedBox(height: 8),
                    Text(
                      'What your campus is talking about right now. '
                      'Room for each corridor, stage for each debate, gone in '
                      '24 hours.',
                      style: PulseType.body(13.5).copyWith(
                        color: PulsePalette.textSecondary,
                        height: 1.5,
                      ),
                    ),
                    const SizedBox(height: 34),
                    Text(
                      awaiting == null ? 'STUDENT EMAIL' : 'SIGN-IN CODE',
                      style: PulseType.telemetry(9.5).copyWith(
                        color: PulsePalette.textTertiary,
                        letterSpacing: 1.3,
                      ),
                    ),
                    const SizedBox(height: 8),
                    if (awaiting == null)
                      TextField(
                        controller: _controller,
                        focusNode: _focus,
                        enabled: !busy,
                        autocorrect: false,
                        keyboardType: TextInputType.emailAddress,
                        textInputAction: TextInputAction.go,
                        onSubmitted: (_) =>
                            busy || !_agreedToRules ? null : _submit(),
                        style: PulseType.body(14.5)
                            .copyWith(color: PulsePalette.textPrimary),
                        decoration: const InputDecoration(
                          hintText: '241551058@kiit.ac.in',
                        ),
                      )
                    else
                      TextField(
                        controller: _codeController,
                        enabled: !busy,
                        autocorrect: false,
                        keyboardType: TextInputType.number,
                        textInputAction: TextInputAction.go,
                        maxLength: 6,
                        onSubmitted: (_) => busy ? null : _submit(),
                        style: PulseType.body(18)
                            .copyWith(color: PulsePalette.textPrimary),
                        decoration: const InputDecoration(
                          hintText: '6-digit code',
                          counterText: '',
                        ),
                      ),
                    const SizedBox(height: 8),
                    Row(
                      children: [
                        const Icon(Icons.info_outline_rounded,
                            size: 12, color: PulsePalette.textTertiary),
                        const SizedBox(width: 6),
                        Expanded(
                          child: Text(
                            awaiting == null
                                ? 'Only @kiit.ac.in roll-number accounts. '
                                    'We email a one-time code to prove it is you.'
                                : awaiting.devCode != null
                                    ? 'Demo mode: your code is ${awaiting.devCode}. '
                                        'In production it arrives by email.'
                                    : 'Code sent to ${awaiting.email}. '
                                        'It expires in 10 minutes.',
                            style: PulseType.body(11)
                                .copyWith(color: PulsePalette.textTertiary),
                          ),
                        ),
                      ],
                    ),
                    if (awaiting == null) ...[
                      const SizedBox(height: 14),
                      Row(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Checkbox(
                            value: _agreedToRules,
                            onChanged: busy
                                ? null
                                : (v) => setState(
                                    () => _agreedToRules = v ?? false),
                          ),
                          Expanded(
                            child: Padding(
                              padding: const EdgeInsets.only(top: 12),
                              child: Text(
                                'I agree to the community rules: no harassment, '
                                'hate, spam or impersonation. Messages can be '
                                'reported, repeat offenders are removed, and '
                                'rooms vanish in 24 hours.',
                                style: PulseType.body(11).copyWith(
                                  color: PulsePalette.textSecondary,
                                  height: 1.45,
                                ),
                              ),
                            ),
                          ),
                        ],
                      ),
                    ],
                    AnimatedSize(
                      duration: PulseMotion.base,
                      alignment: Alignment.topCenter,
                      child: error == null
                          ? const SizedBox(width: double.infinity)
                          : Padding(
                              padding: const EdgeInsets.only(top: 14),
                              child: Container(
                                padding: const EdgeInsets.symmetric(
                                  horizontal: 11,
                                  vertical: 9,
                                ),
                                decoration: BoxDecoration(
                                  color: PulsePalette.coralStage
                                      .withValues(alpha: 0.08),
                                  borderRadius: BorderRadius.circular(8),
                                  border: Border.all(
                                    color: PulsePalette.coralStage
                                        .withValues(alpha: 0.3),
                                  ),
                                ),
                                child: Row(
                                  crossAxisAlignment: CrossAxisAlignment.start,
                                  children: [
                                    const Icon(Icons.error_outline_rounded,
                                        size: 14,
                                        color: PulsePalette.coralStage),
                                    const SizedBox(width: 8),
                                    Expanded(
                                      child: Text(
                                        error,
                                        style: PulseType.body(11.5).copyWith(
                                          color: PulsePalette.coralStage,
                                        ),
                                      ),
                                    ),
                                  ],
                                ),
                              ),
                            ),
                    ),
                    const SizedBox(height: 22),
                    FilledButton(
                      onPressed: busy || (awaiting == null && !_agreedToRules)
                          ? null
                          : _submit,
                      child: busy
                          ? const SizedBox(
                              width: 17,
                              height: 17,
                              child: CircularProgressIndicator(
                                strokeWidth: 2,
                                color: Color(0xFF00160A),
                              ),
                            )
                          : Text(awaiting == null
                              ? 'Email me a code'
                              : 'Enter the campus radar'),
                    ),
                    if (awaiting != null) ...[
                      const SizedBox(height: 10),
                      Center(
                        child: TextButton(
                          onPressed: busy
                              ? null
                              : () => ref
                                  .read(authControllerProvider.notifier)
                                  .backToEmail(),
                          child: const Text('Use a different email'),
                        ),
                      ),
                    ],
                    const SizedBox(height: 18),
                    Center(
                      child: Text(
                        'Ephemeral by design · no follows, no permanent graph',
                        style: PulseType.body(10.5)
                            .copyWith(color: PulsePalette.textTertiary),
                      ),
                    ),
                  ],
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }
}

/// A small animated radar sweep as the brand mark.
class _RadarMark extends StatefulWidget {
  const _RadarMark();

  @override
  State<_RadarMark> createState() => _RadarMarkState();
}

class _RadarMarkState extends State<_RadarMark>
    with SingleTickerProviderStateMixin {
  late final AnimationController _c = AnimationController(
    vsync: this,
    duration: const Duration(milliseconds: 2600),
  )..repeat();

  @override
  void dispose() {
    _c.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return SizedBox(
      width: 62,
      height: 62,
      child: AnimatedBuilder(
        animation: _c,
        builder: (context, _) {
          return Stack(
            alignment: Alignment.center,
            children: [
              for (var i = 1; i <= 3; i++)
                Container(
                  width: 62.0 * i / 3,
                  height: 62.0 * i / 3,
                  decoration: BoxDecoration(
                    shape: BoxShape.circle,
                    border: Border.all(
                      color: PulsePalette.kiitEmerald
                          .withValues(alpha: 0.10 + 0.06 * (3 - i)),
                    ),
                  ),
                ),
              Transform.rotate(
                angle: _c.value * 6.28318530718,
                child: Align(
                  alignment: Alignment.center,
                  child: Container(
                    width: 31,
                    height: 31,
                    decoration: BoxDecoration(
                      gradient: SweepGradient(
                        colors: [
                          PulsePalette.kiitEmerald.withValues(alpha: 0.0),
                          PulsePalette.kiitEmerald.withValues(alpha: 0.35),
                        ],
                        stops: const [0.6, 1.0],
                      ),
                      shape: BoxShape.circle,
                    ),
                  ),
                ),
              ),
              Container(
                width: 7,
                height: 7,
                decoration: const BoxDecoration(
                  color: PulsePalette.kiitEmerald,
                  shape: BoxShape.circle,
                ),
              ),
            ],
          );
        },
      ),
    );
  }
}