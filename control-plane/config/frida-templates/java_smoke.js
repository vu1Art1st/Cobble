Java.perform(function () {
  var activityThread = Java.use('android.app.ActivityThread');
  var application = activityThread.currentApplication();
  send({
    type: 'cobble.java_smoke',
    pid: Process.id,
    arch: Process.arch,
    package_name: application === null ? null : application.getPackageName()
  });
});
setInterval(function () {}, 1000);
