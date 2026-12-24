package app.apu.lab.reading;

import android.app.Activity;
import android.os.Bundle;
import android.view.Gravity;
import android.widget.TextView;

public final class ReadingActivity extends Activity {
    @Override public void onCreate(Bundle state) {
        super.onCreate(state);
        TextView label = new TextView(this);
        label.setText(getTitle());
        label.setGravity(Gravity.CENTER);
        label.setKeepScreenOn(true);
        setContentView(label);
    }
}
